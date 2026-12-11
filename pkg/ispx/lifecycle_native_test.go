//go:build !js

package ispx

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/goplus/ixgo"
	"github.com/goplus/ixgo/xgobuild"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/engine/wrap"
	"github.com/goplus/spx/v4/internal/spxdebug"
	"github.com/goplus/spx/v4/internal/spxdebug/debugtest"
	"github.com/goplus/spx/v4/internal/spxdebug/probe"
	gdx "github.com/goplus/spx/v4/pkg/spx/pkg/engine"
)

type interpreterExitBackend struct {
	gdx.IExtMgr
	exit func(int64)
}

type interpreterPlatform struct{ gdx.IPlatformMgr }

func TestInitRejectsWidgetPatch(t *testing.T) {
	// ixgo registers source processors process-wide and has no unregister operation.
	const child = "SPX_TEST_REJECT_WIDGET_PATCH"
	if os.Getenv(child) != "1" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$")
		cmd.Env = append(os.Environ(), child+"=1")
		if dir := os.Getenv("GOCOVERDIR"); dir != "" {
			cmd.Args = append(cmd.Args, "-test.gocoverdir="+dir)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("isolated Init: %v\n%s", err, out)
		}
		return
	}

	ctx := ixgo.NewContext(xgobuild.StaticLoad)
	for _, path := range preloadImportPaths {
		if _, err := ctx.Loader.Import(path); err != nil {
			t.Fatal(err)
		}
	}
	rejected := errors.New("source processor rejected the widget patch")
	ixgo.RegisterFileProcess(".go", func(_ *ixgo.Context, filename string, _ any) ([]byte, error) {
		if filename != spxPackagePath+"_patch.go" {
			t.Fatalf("unexpected source file %q", filename)
		}
		return nil, rejected
	})
	if err := Init(ctx); !errors.Is(err, rejected) {
		t.Fatalf("Init() = %v, want wrapped patch error", err)
	}
	if ixgoCtx != nil {
		t.Fatal("Init published the context after the patch was rejected")
	}
}

func TestInterpreterWaitsForRun(t *testing.T) {
	for _, tc := range []struct {
		name string
		stop func() error
	}{
		{"shutdown", Shutdown},
		{"rebuild", func() error { return Build(map[string][]byte{"main.xgo": []byte("func main() {}")}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateInterpreter(t)
			synctest.Test(t, func(t *testing.T) {
				waitForActiveRun(t, tc.stop)
			})
		})
	}
}

func waitForActiveRun(t *testing.T, stop func() error) {
	t.Helper()
	var exits []int64
	setInterpreterExitBackend(t, func(code int64) { exits = append(exits, code) })

	entered, release := make(chan struct{}), make(chan struct{})
	releaseRun := sync.OnceFunc(func() { close(release) })
	defer releaseRun()
	ctx := ixgo.NewContext(ixgo.SupportMultipleInterp | xgobuild.StaticLoad)
	ctx.RegisterExternal("main.wait", func() { close(entered); <-release })
	if err := Init(ctx); err != nil {
		t.Fatal(err)
	}
	if err := Build(map[string][]byte{"main.xgo": []byte("func wait() {}\nfunc main() { wait() }\n")}); err != nil {
		t.Fatal(err)
	}
	go func() {
		if code, err := Run(); code != 0 || err != nil {
			t.Errorf("Run() = %d, %v", code, err)
		}
	}()
	<-entered
	requireInterpreterPanic(t, "ispx: already running", func() { _, _ = Run() })

	stopped := false
	go func() {
		if err := stop(); err != nil {
			t.Errorf("stopping interpreter: %v", err)
		}
		stopped = true
	}()
	synctest.Wait()
	if len(exits) != 1 || exits[0] != 0 || stopped {
		t.Fatalf("while running: exit requests %v, stop returned %v", exits, stopped)
	}
	releaseRun()
	synctest.Wait()
	if !stopped || runDone != nil {
		t.Fatal("stop did not finish after Run completed")
	}
}

func setInterpreterExitBackend(t *testing.T, exit func(int64)) {
	previousExt, previousPlatform := gdx.ExtMgr, gdx.PlatformMgr
	wrap.Init(func(call func()) { call() })
	gdx.ExtMgr, gdx.PlatformMgr = interpreterExitBackend{exit: exit}, interpreterPlatform{}
	t.Cleanup(func() {
		gdx.ExtMgr, gdx.PlatformMgr = previousExt, previousPlatform
		wrap.Init(engine.WaitMainThread)
	})
}

func connectTestProbe(t *testing.T, breakpoints map[string][]int) (*probe.Client, *debugtest.Peer) {
	t.Helper()
	env, accept := debugtest.Listen(t)
	clients := make(chan *probe.Client, 1)
	go func() {
		client, err := probe.Connect(env)
		if err != nil {
			t.Error(err)
		}
		clients <- client
	}()
	peer := accept(spxdebug.Message{Type: spxdebug.Breakpoints, Breakpoints: breakpoints})
	client := <-clients
	if client == nil {
		t.Fatal("probe did not connect")
	}
	t.Cleanup(client.Close)
	return client, peer
}

func TestRebuildAndShutdownReleaseScriptBreakpoints(t *testing.T) {
	client, peer := connectTestProbe(t, map[string][]int{"main.xgo": {3, 4}})
	initTestInterpreter(t, WithScriptDebugger(client))
	setInterpreterExitBackend(t, func(int64) {})
	build := func(entry string) error {
		return Build(map[string][]byte{"main.xgo": []byte("var n int\nfunc callback() {\n n = 1\n n++\n}\nfunc main() {" + entry + "}\n")})
	}
	if err := build("callback()"); err != nil {
		t.Fatal(err)
	}
	// Shutdown before the first Run is idle and keeps the newly built debugger.
	if err := Shutdown(); err != nil {
		t.Fatal(err)
	}
	for i, stop := range []func() error{func() error { return build("") }, Shutdown} {
		peer.Read(spxdebug.Locations)
		ran := make(chan error, 1)
		if i == 0 {
			go func() { _, err := Run(); ran <- err }()
		} else {
			// Native games install callbacks that the engine calls after main returns.
			if _, err := Run(); err != nil {
				t.Fatal(err)
			}
			callback, ok := ixgoInterp.GetFunc("callback")
			if !ok {
				t.Fatal("missing rebuilt callback")
			}
			go func() { callback.(func())(); ran <- nil }()
		}
		if msg := peer.Read(spxdebug.Stopped); len(msg.Frames) == 0 || msg.Frames[0].Source != "main.xgo" || msg.Frames[0].Line != 3 {
			t.Fatalf("unexpected stop %+v", msg)
		}
		stopped := make(chan error, 1)
		go func() { stopped <- stop() }()
		select {
		case err := <-stopped:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			client.Close()
			<-stopped
			t.Fatal("stopping the interpreter required an editor command")
		}
		if err := <-ran; err != nil {
			t.Fatal(err)
		}
	}
}

func (b interpreterExitBackend) RequestExit(code int64) { b.exit(code) }

func (interpreterPlatform) IsMainThread() bool { return true }

.DEFAULT_GOAL := help

export GODOT_SRC SPX_MODULE_SRC

DEMO_INDEX ?= 3
APK_PROJECT_DIR ?= tutorial/00-Hello

PORT    ?=
WATCH   ?= 0
MOVIE   ?= false
WEB     ?= 0
WEB_MODE = $(or $(strip $(MODE)),normal)

DEMO_TARGETS := run runnative rune editor
ENGINE_TARGETS := build-editor build-desktop build-android build-ios
BUILDCTL_TARGETS := install install-global setup setup-web dev doctor download \
	list-demos template-editor $(DEMO_TARGETS) runweb stop stop-all \
	$(ENGINE_TARGETS) build-web build-wasm export-pack export-web install-apk buildctl clean-assets
LOCKED_GO_TARGETS := format generate-bindings generate-runtime
PIN_TARGETS := pin-godot pin-godot-unpublished pin-godot-candidate

.PHONY: $(BUILDCTL_TARGETS) $(LOCKED_GO_TARGETS) $(PIN_TARGETS)
.PHONY: help help-advanced generate clean-projects bump-release

WEB_TRUE := 1 true TRUE yes YES on ON
WEB_FALSE := 0 false FALSE no NO off OFF
ifneq ($(filter install install-global,$(MAKECMDGOALS)),)
ifeq ($(and $(filter 1,$(words $(WEB))),$(filter $(WEB_TRUE) $(WEB_FALSE),$(WEB))),)
$(error invalid WEB "$(WEB)". Use WEB=0 or WEB=1)
endif
endif

# Preserve an explicit 0 so callers can turn off a default.
bool-flag = $(if $(strip $(2)),--$(1)="$(strip $(2))")
force-flag = $(call bool-flag,force,$(FORCE))
install-flags = $(if $(filter $(WEB_TRUE),$(WEB)),--web="$(WEB_MODE)") $(force-flag)
download-flags = $(if $(strip $(PLATFORM)),--platform "$(strip $(PLATFORM))",--runtime) \
	$(if $(strip $(MODE)),--mode "$(strip $(MODE))")
web-build-flags = --mode "$(WEB_MODE)" $(call bool-flag,web-link-optimize,$(WEB_LINK_OPTIMIZE))

## Setup and development
install: ## Install in .spx/bin and register spx. Add WEB=1 or FORCE=1
	$(BUILDCTL_CMD) install $(install-flags)

install-global: ### Install a standalone CLI in Go's bin directory
	$(BUILDCTL_CMD) install --global $(install-flags)

setup: ## Prepare the published host editor and desktop runtime
	$(BUILDCTL_CMD) setup host --published-runtime

setup-web: ## Prepare Web only. MODE=normal|minigame|miniprogram
	$(BUILDCTL_CMD) setup web --mode "$(WEB_MODE)"

dev: ## Build changed local tools and runtimes. Usage: make dev [MODE=normal|minigame|miniprogram] [FORCE=1]
	$(BUILDCTL_CMD) build dev $(web-build-flags) $(force-flag)

doctor: ## Check build settings and the selected CLI
	$(BUILDCTL_CMD) doctor

download: ### Fetch the host runtime or a template with PLATFORM=web|android|ios
	$(BUILDCTL_CMD) engine download $(download-flags)

## Demos and previews
list-demos: ## List tutorials and their DEMO_INDEX values
	$(BUILDCTL_CMD) workflow list-demos

template-editor: ### Open the template project in the editor
	$(BUILDCTL_CMD) workflow open-template-editor

run: ## Run a desktop demo. DEMO_INDEX=2 selects 00-Hello
runnative: ### Run a compiled demo
rune: ### Run a demo with the editor runtime
editor: ### Open a demo in the Godot editor
$(DEMO_TARGETS):
	$(BUILDCTL_CMD) workflow run-demo --demo-index "$(DEMO_INDEX)" --mode $@ --movie "$(MOVIE)"

runweb: ## Run demo on web: make runweb DEMO_INDEX=N [WATCH=1]
	$(BUILDCTL_CMD) workflow run-demo --demo-index "$(DEMO_INDEX)" --mode web $(if $(strip $(PORT)),--port "$(PORT)") --watch="$(WATCH)"

stop: ## Stop Web previews in this worktree
	$(BUILDCTL_CMD) workflow stop-web

stop-all: ### Stop Web previews across all worktrees
	$(BUILDCTL_CMD) workflow stop-web --all

## Engine and interpreter builds
build-editor: ### Build the host editor
build-desktop: ### Build the desktop runtime and resource pack
build-android: ### Build the Android template
build-ios: ### Build the iOS template
$(ENGINE_TARGETS):
	$(BUILDCTL_CMD) build $(@:build-%=%)

build-web: ### Build the Web template for MODE. Set WEB_LINK_OPTIMIZE=1 for release
	$(BUILDCTL_CMD) build web $(web-build-flags)

build-wasm: ### Build ispx.wasm. BROTLI=1 compresses it and the normal Web engine
	$(BUILDCTL_CMD) runtime build-wasm $(call bool-flag,opt,$(BROTLI))

## Export and deploy
export-pack: ### Export the runtime resource pack
	$(BUILDCTL_CMD) runtime export-pack

export-web: ### Export the Web runtime bundle for MODE
	$(BUILDCTL_CMD) runtime export-web --mode "$(WEB_MODE)"

install-apk: ### Export and install an Android APK from APK_PROJECT_DIR
	$(BUILDCTL_CMD) workflow install-apk --project-dir "$(APK_PROJECT_DIR)"

## Developer tools
buildctl: ### Compile the local build tool in .bin

generate: ### Generate bindings and runtime registrations, then format Go code
	$(MAKE) generate-bindings
	$(MAKE) generate-runtime
	$(MAKE) format

generate-bindings: ### Generate Godot and GDExtension bindings
	cd ./internal/cmd/codegen && $(LOCKED_GO) run .

generate-runtime: ### Generate interpreter registrations and icall filters
	$(LOCKED_GO) generate ./pkg/ispx

format: ### Format Go sources, including the Web interpreter
	$(LOCKED_GO) fmt ./...
	GOOS=js GOARCH=wasm $(LOCKED_GO) fmt ./cmd/ispx

## Cleanup
clean-assets: ### Remove SPX assets from this worktree's installation directory
	$(BUILDCTL_CMD) tool clean-assets

clean-projects: ### Remove generated files from tutorials and test projects
	@find -P tutorial test \( \
		-type d \( -name '.temp' -o -name 'project' \) -prune -print -o \
		-type f \( -name '.gdspx_web_server*.pid' -o -name 'go.mod' -o -name 'go.sum' -o -name 'gox.mod' -o -name 'xgo_autogen.go' \) -print \
	\) | sort | while IFS= read -r path; do \
		rm -rf "$$path" || exit 1; \
		echo "removed $$path"; \
	done

## Release
bump-release: ### Advance SPX_VERSION and snapshot RUNTIME_VERSION [RUNTIME_ABI=N]
	@test -n "$(strip $(SPX_VERSION))" && test -n "$(strip $(RUNTIME_VERSION))" || \
		{ echo 'Usage: make bump-release SPX_VERSION=v4.x.y RUNTIME_VERSION=x.y.z [RUNTIME_ABI=N]' >&2; exit 2; }
	python3 .github/scripts/release/bump.py "$(SPX_VERSION)" "$(RUNTIME_VERSION)"$(if $(strip $(RUNTIME_ABI)), --runtime-abi "$(RUNTIME_ABI)")
	git diff --check

pin-godot: ### Pin GODOT_SHA on the locked ref or set GODOT_REF
pin-godot-unpublished: ### Replace an unpublished snapshot with GODOT_SHA
pin-godot-candidate: ### Pin GODOT_SHA for pre-merge validation only
pin-godot: override PIN_GODOT_POLICY :=
pin-godot-unpublished: override PIN_GODOT_POLICY := --unpublished
pin-godot-candidate: override PIN_GODOT_POLICY := --premerge
$(PIN_TARGETS):
	@test -n "$(strip $(GODOT_SHA))" || { echo 'Usage: make $@ GODOT_SHA=<full-sha> [GODOT_REF=<branch-or-tag>]' >&2; exit 2; }
	@test -z "$(strip $(UNPUBLISHED_RUNTIME))" || { echo 'UNPUBLISHED_RUNTIME was replaced by the pin-godot-unpublished target.' >&2; exit 2; }
	@test -z "$(strip $(GODOT_PREMERGE_CANDIDATE))" || { echo 'GODOT_PREMERGE_CANDIDATE was replaced by the pin-godot-candidate target.' >&2; exit 2; }
	python3 .github/scripts/runtime/lock_snapshot.py pin-godot "$(GODOT_SHA)"$(if $(strip $(GODOT_REF)), --ref "$(GODOT_REF)")$(if $(PIN_GODOT_POLICY), $(PIN_GODOT_POLICY))

# Use ## for common commands and ### for commands shown only in the full list.
## Help
help: ### Show common commands
help-advanced: ## Show all commands
help help-advanced:
	@awk -F ': ##+ ' -v all="$(filter help-advanced,$@)" '\
		/^## / { group = substr($$0, 4); next } \
		/^[a-z-]+: ##+ / && (all || !/: ### /) { \
			if (group) { print gap group; group = ""; gap = "\n" } \
			if (!all) sub(/([.] Usage)?: make .*/, "", $$2); \
			printf "  make %-*s %s\n", all ? 22 : 14, $$1, $$2 \
		}' "$(firstword $(MAKEFILE_LIST))"

# Read toolchain settings and scan sources only for targets that need them.
MACOS_GO_TOOLCHAIN := cmd/internal/macos_go_toolchain.sh
RUNTIME_LOCK := internal/release/runtime.lock.json
ifneq ($(filter $(BUILDCTL_TARGETS) .bin/buildctl%,$(MAKECMDGOALS)),)
BUILDCTL_BIN := .bin/buildctl$(shell go env GOEXE)
BUILDCTL_CMD := $(BUILDCTL_BIN)
BUILDCTL_SOURCES := go.mod $(wildcard go.sum) $(MACOS_GO_TOOLCHAIN) $(RUNTIME_LOCK) \
	$(wildcard internal/release/runtime_locks/*.json) \
	$(shell find cmd internal -type f -name '*.go' ! -name '*_test.go' | LC_ALL=C sort)

$(BUILDCTL_TARGETS): $(BUILDCTL_BIN)
$(BUILDCTL_BIN): $(BUILDCTL_SOURCES)
	@mkdir -p $(dir $@)
	@bash -c 'set -euo pipefail; . "$$1"; configure_macos_go_toolchain; macos_go_toolchain_go_build -o "$$2" ./internal/cmd/buildctl' _ "$(MACOS_GO_TOOLCHAIN)" "$@"
endif

ifneq ($(filter $(LOCKED_GO_TARGETS),$(MAKECMDGOALS)),)
GO_TOOLCHAIN := go$(shell python3 -c 'import json; print(json.load(open("$(RUNTIME_LOCK)"))["toolchain"]["go"])')
ifeq ($(shell go env GOHOSTOS),darwin)
LOCKED_GO := bash "$(CURDIR)/$(MACOS_GO_TOOLCHAIN)" $(GO_TOOLCHAIN)
else
LOCKED_GO := env GOTOOLCHAIN=$(GO_TOOLCHAIN) go
endif
endif

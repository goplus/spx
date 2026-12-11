// SPDX-License-Identifier: Apache-2.0
#include <stdio.h>
#include <stdlib.h>

#ifdef _WIN32
#include <windows.h>
#else
#include <dlfcn.h>
#include <unistd.h>
#endif

// Load the bridge, then wait for the debugger before calling into Go.
int main(int argc, char **argv) {
    if (argc < 2) return 1;
#ifdef _WIN32
    HMODULE lib = LoadLibraryA(argv[1]);
    int (*run_go)(void) = lib ? (int (*)(void))GetProcAddress(lib, "runGo") : NULL;
#else
    void *lib = dlopen(argv[1], RTLD_NOW);
    int (*run_go)(void) = lib ? (int (*)(void))dlsym(lib, "runGo") : NULL;
#endif
    if (!run_go) return 1;
    puts("ready");
    fflush(stdout);
    // Attaching debugserver can interrupt a blocking terminal read on macOS.
    // Accept commands independently of the debugger's stdio and signals.
    while (remove("quit") != 0) {
        if (remove("run") == 0) {
            if (run_go() != 31) return 1;
            puts("returned from Go");
            fflush(stdout);
        }
#ifdef _WIN32
        Sleep(10);
#else
        usleep(10000);
#endif
    }
    return 0;
}

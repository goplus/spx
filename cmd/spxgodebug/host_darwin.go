// SPDX-License-Identifier: Apache-2.0

package main

/*
#include <libproc.h>
#include <mach/vm_prot.h>
#include <sys/proc_info.h>
*/
import "C"

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

const bridgeName = "gdspx-darwin-" + runtime.GOARCH + ".dylib"

// libproc reports the paths and ASLR addresses of file-backed regions in the
// selected engine. Match the executable mapping of the bridge at file offset
// zero, which contains the dylib header. No process memory is read here.
func findBridge(pid int) (string, uint64, error) {
	var region C.struct_proc_regionwithpathinfo
	size := C.int(unsafe.Sizeof(region))
	for cursor := uint64(0); ; {
		n, err := C.proc_pidinfo(C.int(pid), C.PROC_PIDREGIONPATHINFO, C.uint64_t(cursor), unsafe.Pointer(&region), size)
		if n == 0 && errors.Is(err, syscall.EINVAL) {
			return "", 0, errNotLoaded // end of the process's region map
		}
		if n != size {
			return "", 0, fmt.Errorf("inspect mappings of PID %d: %v (read %d of %d bytes)", pid, err, n, size)
		}
		info := &region.prp_prinfo
		if info.pri_offset == 0 && info.pri_protection&C.VM_PROT_EXECUTE != 0 {
			path := C.GoString(&region.prp_vip.vip_path[0])
			if filepath.Base(path) == bridgeName {
				return path, uint64(info.pri_address), nil
			}
		}
		next := uint64(info.pri_address) + uint64(info.pri_size)
		if next <= cursor {
			return "", 0, errors.New("invalid macOS process region bounds")
		}
		cursor = next
	}
}

func supervise([]string) (int, error) {
	return 2, errors.New("engine supervision is only used on Linux")
}

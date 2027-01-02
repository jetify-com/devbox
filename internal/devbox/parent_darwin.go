// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package devbox

import (
	"os"

	"golang.org/x/sys/unix"
)

// parentProcessName returns the name of the process that started this one, or
// an empty string if it can't be determined.
func parentProcessName() string {
	proc, err := unix.SysctlKinfoProc("kern.proc.pid", os.Getppid())
	if err != nil {
		return ""
	}
	return unix.ByteSliceToString(proc.Proc.P_comm[:])
}

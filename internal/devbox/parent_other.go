// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

//go:build !darwin

package devbox

import (
	"fmt"
	"os"
	"strings"
)

// parentProcessName returns the name of the process that started this one, or
// an empty string if it can't be determined.
func parentProcessName() string {
	comm, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", os.Getppid()))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(comm))
}

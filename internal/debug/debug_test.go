// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package debug

import "testing"

func TestRecoverSetsExitCode(t *testing.T) {
	run := func(f func()) (exitCode int) {
		defer Recover(&exitCode)
		f()
		return 0
	}

	if got := run(func() {}); got != 0 {
		t.Errorf("got exit code %d without a panic, want 0", got)
	}
	if got := run(func() { panic("test") }); got != 1 {
		t.Errorf("got exit code %d after a panic, want 1", got)
	}
}

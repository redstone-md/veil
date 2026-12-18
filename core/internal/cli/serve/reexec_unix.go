//go:build unix

package serve

import (
	"os"
	"syscall"
)

// canReexec reports whether restart can start the process again in place.
const canReexec = true

// reexec replaces the process with a fresh start of exe and the same
// arguments and environment. The PID stays, so systemd, Docker and a shell
// all keep the process as theirs.
func reexec(exe string) error {
	return syscall.Exec(exe, os.Args, os.Environ())
}

//go:build !unix

package serve

import "errors"

// canReexec is false where a process cannot replace itself; such nodes do
// not offer restart or update to the panel.
const canReexec = false

func reexec(string) error { return errors.New("restart is not supported on this platform") }

//go:build !unix

package backup

// freeBytes cannot read free space on this platform; checkSpace skips.
func freeBytes(string) (int64, bool) { return 0, false }

//go:build !unix

package reviewlog

func withFileLock(_ string, fn func() error) error {
	return fn()
}

//go:build !unix

package tui

import (
	"errors"
	"os"
	"time"
)

type fileIdentity struct {
	valid   bool
	size    int64
	modTime time.Time
}

func fileIdentityOf(fi os.FileInfo) fileIdentity {
	if fi == nil {
		return fileIdentity{}
	}
	return fileIdentity{valid: true, size: fi.Size(), modTime: fi.ModTime()}
}

func fileIdentityChanged(prev, cur fileIdentity) bool {
	if !prev.valid || !cur.valid {
		return false
	}
	return !cur.modTime.Equal(prev.modTime) || cur.size != prev.size
}

func notifyHotReloadSignal() (<-chan os.Signal, func()) {
	return nil, func() {}
}

func execHotReload(_, statePath string) error {
	if statePath != "" {
		_ = os.Remove(statePath)
	}
	return errors.New("in-place hot reload is only supported on unix")
}

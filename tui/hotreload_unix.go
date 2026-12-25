//go:build unix

package tui

import (
	"errors"
	"os"
	"os/signal"
	"syscall"
	"time"
)

type fileIdentity struct {
	valid   bool
	dev     uint64
	ino     uint64
	size    int64
	modTime time.Time
}

func fileIdentityOf(fi os.FileInfo) fileIdentity {
	if fi == nil {
		return fileIdentity{}
	}
	id := fileIdentity{
		valid:   true,
		size:    fi.Size(),
		modTime: fi.ModTime(),
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st != nil {
		id.dev = uint64(st.Dev)
		id.ino = uint64(st.Ino)
	}
	return id
}

func fileIdentityChanged(prev, cur fileIdentity) bool {
	if !prev.valid || !cur.valid {
		return false
	}
	if prev.ino != 0 && cur.ino != 0 && (prev.dev != cur.dev || prev.ino != cur.ino) {
		return true
	}
	return !cur.modTime.Equal(prev.modTime) || cur.size != prev.size
}

func notifyHotReloadSignal() (<-chan os.Signal, func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGUSR1)
	return ch, func() { signal.Stop(ch) }
}

func execHotReload(cachedBinPath, statePath string) error {
	binPath := cleanExecutablePath(cachedBinPath)
	if binPath == "" {
		binPath = resolveExecutablePath()
	} else if _, err := os.Stat(binPath); err != nil {
		if resolved := resolveExecutablePath(); resolved != "" {
			binPath = resolved
		}
	}
	if binPath == "" {
		if statePath != "" {
			_ = os.Remove(statePath)
		}
		return errors.New("hot reload: unable to resolve executable path")
	}
	args := make([]string, len(os.Args))
	copy(args, os.Args)
	if len(args) > 0 {
		args[0] = binPath
	} else {
		args = []string{binPath}
	}
	env := envWithReloadState(os.Environ(), statePath)
	var err error
	for attempt := range 6 {
		err = syscall.Exec(binPath, args, env)
		if !errors.Is(err, syscall.ETXTBSY) && !errors.Is(err, syscall.ENOENT) {
			break
		}
		if attempt < 5 {
			time.Sleep(40 * time.Millisecond)
		}
	}
	if statePath != "" {
		_ = os.Remove(statePath)
	}
	return err
}

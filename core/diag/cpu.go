package diag

import (
	"io"
	rpprof "runtime/pprof"
)

func startCPUProfile(w io.Writer) error { return rpprof.StartCPUProfile(w) }
func stopCPUProfile()                   { rpprof.StopCPUProfile() }

//go:build !linux

package diff

import "context"

func runDifftMemfd(ctx context.Context, bin, langName string, baseArgs []string, oldBytes, newBytes []byte) ([]byte, bool) {
	return nil, false
}

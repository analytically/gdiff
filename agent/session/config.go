package session

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/analytically/gdiff/core/config"
)

const (
	DefaultHost = "127.0.0.1"
	DefaultPort = 47657
)

// BrokerConfig holds resolved host/port/origin settings for the local session daemon.
type BrokerConfig struct {
	Host       string
	Port       int
	HTTPOrigin string
	WSOrigin   string
}

// Disabled returns true when GDIFF_MCP_DISABLE=1.
func Disabled() bool {
	return os.Getenv("GDIFF_MCP_DISABLE") == "1"
}

// IsLoopbackHost reports whether host stays on loopback.
func IsLoopbackHost(host string) bool {
	h := strings.TrimSpace(strings.ToLower(host))
	if h == "" {
		return false
	}
	if h == "localhost" || h == "::1" || h == "0:0:0:0:0:0:0:1" {
		return true
	}
	if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		return IsLoopbackHost(h[1 : len(h)-1])
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// ResolveConfig reads GDIFF_MCP_HOST / GDIFF_MCP_PORT and enforces loopback-only binding.
func ResolveConfig() (BrokerConfig, error) {
	host := strings.TrimSpace(os.Getenv("GDIFF_MCP_HOST"))
	if host == "" {
		host = DefaultHost
	}
	port := DefaultPort
	if raw := strings.TrimSpace(os.Getenv("GDIFF_MCP_PORT")); raw != "" {
		if p, err := strconv.Atoi(raw); err == nil && p > 0 && p <= 65535 {
			port = p
		}
	}
	if !IsLoopbackHost(host) && os.Getenv("GDIFF_MCP_UNSAFE_ALLOW_REMOTE") != "1" {
		return BrokerConfig{}, fmt.Errorf(
			"Session broker refuses to bind %s:%d because it is local-only by default. Use a loopback host such as 127.0.0.1, localhost, or ::1, or set GDIFF_MCP_UNSAFE_ALLOW_REMOTE=1 if you intentionally want remote access.",
			host, port,
		)
	}
	urlHost := host
	if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		urlHost = "[" + host + "]"
	}
	return BrokerConfig{
		Host:       host,
		Port:       port,
		HTTPOrigin: fmt.Sprintf("http://%s:%d", urlHost, port),
		WSOrigin:   fmt.Sprintf("ws://%s:%d", urlHost, port),
	}, nil
}

// RuntimeDir returns the owner-private directory for daemon runtime state.
func RuntimeDir() string {
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" && filepath.IsAbs(d) {
		return filepath.Join(d, "gdiff-daemon")
	}
	if d := config.UserStateDir(); d != "" {
		return filepath.Join(d, "gdiff", "runtime")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("gdiff-daemon-%d", os.Getuid()))
}

// TokenPath returns the daemon auth token file path.
func TokenPath() string {
	return filepath.Join(RuntimeDir(), "token")
}

// PIDPath returns the daemon PID file path.
func PIDPath() string {
	return filepath.Join(RuntimeDir(), "daemon.pid")
}

// LoadOrCreateToken returns the owner-private bearer token for loopback daemon calls.
func LoadOrCreateToken() (string, error) {
	dir := RuntimeDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", fmt.Errorf("unsafe session runtime directory %q", dir)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", fmt.Errorf("failed to secure session runtime directory %q: %w", dir, err)
	}
	if info, err = os.Lstat(dir); err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return "", fmt.Errorf("unsafe session runtime directory permissions on %q", dir)
	}

	p := TokenPath()
	if data, err := os.ReadFile(p); err == nil {
		tok := strings.TrimSpace(string(data))
		if len(tok) >= 16 {
			return tok, nil
		}
	}
	var buf [24]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(buf[:])
	tmp, err := os.CreateTemp(dir, ".token-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return "", err
	}
	if _, err := tmp.WriteString(tok + "\n"); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return "", err
	}
	if err := os.Rename(tmpName, p); err != nil {
		_ = os.Remove(tmpName)
		return "", err
	}
	// Re-read after atomic rename so concurrent initializers converge on the winning token.
	if data, err := os.ReadFile(p); err == nil {
		if diskTok := strings.TrimSpace(string(data)); len(diskTok) >= 16 {
			return diskTok, nil
		}
	}
	return tok, nil
}

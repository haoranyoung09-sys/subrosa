//go:build !windows

package launcher

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

var (
	inProcLocksMu sync.Mutex
	inProcLocks   = map[string]*sync.Mutex{}
)

func localMutexForKey(key string) *sync.Mutex {
	inProcLocksMu.Lock()
	defer inProcLocksMu.Unlock()
	mu, ok := inProcLocks[key]
	if !ok {
		mu = &sync.Mutex{}
		inProcLocks[key] = mu
	}
	return mu
}

// WithStateLock serializes state operations on non-Windows platforms via an in-process mutex + exclusive lock file.
func WithStateLock(ctx context.Context, stateDir, port string, fn func() error) error {
	localMu := localMutexForKey(stateDir + ":" + port)
	localMu.Lock()
	defer localMu.Unlock()

	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	lockPath := filepath.Join(stateDir, "state.lock")
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = f.Close()
			defer func() { _ = os.Remove(lockPath) }()
			return fn()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// StartHiddenServer starts subrosa in the background on non-Windows platforms.
func StartHiddenServer(exePath string, extraEnv []string) (int, error) {
	cmd := exec.Command(exePath)
	cmd.Dir = filepath.Dir(exePath)
	cmd.Env = append(os.Environ(), extraEnv...)
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("start server %s: %w", exePath, err)
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	return pid, nil
}

// ProcessIdentity reports whether pid exists on non-Windows platforms.
func ProcessIdentity(pid int) (string, bool) {
	if !IsPIDAlive(pid) {
		return "", false
	}
	return "", true
}

// IsPIDAlive checks whether a process exists via signal 0 on Unix-like systems.
func IsPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}

// TerminatePID sends SIGTERM/Kill to the target process.
func TerminatePID(pid int) error {
	if pid <= 0 {
		return nil
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}

// ShowErrorDialog writes the error to stderr on non-Windows platforms.
func ShowErrorDialog(title, message string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, message)
}

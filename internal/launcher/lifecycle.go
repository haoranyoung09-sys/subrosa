package launcher

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	locksDirName   = "locks"
	lockFilePrefix = "win-"
	lockFileSuffix = ".lock"
	serverPIDFile  = "server.pid"
)

// SessionManager tracks active desktop windows and an optional launcher-managed subrosa server PID
// so multiple windows can share one server and closing the final window shuts down cleanly.
type SessionManager struct {
	baseDir string
	isAlive func(int) bool
}

// NewSessionManager creates a SessionManager rooted at baseDir.
func NewSessionManager(baseDir string, isAlive func(int) bool) *SessionManager {
	if isAlive == nil {
		isAlive = IsPIDAlive
	}
	return &SessionManager{
		baseDir: baseDir,
		isAlive: isAlive,
	}
}

func (m *SessionManager) locksDir() string {
	return filepath.Join(m.baseDir, locksDirName)
}

func (m *SessionManager) serverPIDPath() string {
	return filepath.Join(m.baseDir, serverPIDFile)
}

// AcquireWindowLock registers an active launcher window PID and returns its lock file path.
func (m *SessionManager) AcquireWindowLock(pid int) (string, error) {
	if err := os.MkdirAll(m.locksDir(), 0o700); err != nil {
		return "", err
	}
	lockPath := filepath.Join(m.locksDir(), fmt.Sprintf("%s%d%s", lockFilePrefix, pid, lockFileSuffix))
	if err := os.WriteFile(lockPath, []byte(strconv.Itoa(pid)), 0o600); err != nil {
		return "", err
	}
	return lockPath, nil
}

// ReleaseWindowLock deletes a window's lock file. Missing files are ignored.
func (m *SessionManager) ReleaseWindowLock(lockPath string) error {
	if strings.TrimSpace(lockPath) == "" {
		return nil
	}
	err := os.Remove(lockPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// RecordManagedServer saves the PID of a subrosa.exe child spawned by the launcher.
func (m *SessionManager) RecordManagedServer(pid int) error {
	if err := os.MkdirAll(m.baseDir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(m.serverPIDPath(), []byte(strconv.Itoa(pid)), 0o600)
}

// ClaimManagedServerShutdown prunes stale locks for dead PIDs and, when zero live window locks remain,
// claims and deletes server.pid, returning (serverPID, true, nil) if the managed server is still alive.
// External servers (not started by the launcher, i.e., no server.pid) always return (0, false, nil).
func (m *SessionManager) ClaimManagedServerShutdown() (int, bool, error) {
	entries, err := os.ReadDir(m.locksDir())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, false, err
	}

	liveLocks := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, lockFilePrefix) || !strings.HasSuffix(name, lockFileSuffix) {
			continue
		}
		pidStr := strings.TrimSuffix(strings.TrimPrefix(name, lockFilePrefix), lockFileSuffix)
		pid, pErr := strconv.Atoi(pidStr)
		fullPath := filepath.Join(m.locksDir(), name)
		if pErr != nil || pid <= 0 || !m.isAlive(pid) {
			_ = os.Remove(fullPath)
			continue
		}
		liveLocks++
	}

	if liveLocks > 0 {
		return 0, false, nil
	}

	raw, err := os.ReadFile(m.serverPIDPath())
	if errors.Is(err, os.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	_ = os.Remove(m.serverPIDPath())

	serverPID, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || serverPID <= 0 {
		return 0, false, nil
	}
	if !m.isAlive(serverPID) {
		return 0, false, nil
	}
	return serverPID, true, nil
}

// CreateTempProfile creates a fresh ephemeral browser profile directory under baseDir.
func (m *SessionManager) CreateTempProfile() (string, error) {
	if err := os.MkdirAll(m.baseDir, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(m.baseDir, "profile-")
}

// RemoveTempProfile best-effort removes an ephemeral profile directory, retrying briefly
// to tolerate Chromium helper subprocesses releasing file handles right after window close.
func RemoveTempProfile(profileDir string) {
	if strings.TrimSpace(profileDir) == "" {
		return
	}
	for i := 0; i < 6; i++ {
		if err := os.RemoveAll(profileDir); err == nil {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// CheckHealth performs a single HTTP GET probe against healthURL and returns true on 200 OK.
func CheckHealth(ctx context.Context, client *http.Client, healthURL string) bool {
	if client == nil {
		client = &http.Client{Timeout: 350 * time.Millisecond}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// WaitForHealth polls healthURL every interval until CheckHealth succeeds or ctx is cancelled.
func WaitForHealth(ctx context.Context, client *http.Client, healthURL string, interval time.Duration) error {
	if interval <= 0 {
		interval = 50 * time.Millisecond
	}
	if CheckHealth(ctx, client, healthURL) {
		return nil
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("subrosa server did not become ready at %s: %w", healthURL, ctx.Err())
		case <-ticker.C:
			if CheckHealth(ctx, client, healthURL) {
				return nil
			}
		}
	}
}

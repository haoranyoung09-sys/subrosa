package launcher

import (
	"context"
	"encoding/json"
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
	profilePrefix  = "profile-"
)

// SessionManager tracks active desktop windows and an optional launcher-managed subrosa server PID
// (paired with its process creation identity to prevent PID-reuse kills) so multiple windows can
// share one server and closing the final window shuts down and scrubs profiles cleanly.
type SessionManager struct {
	baseDir      string
	procIdentity func(int) (string, bool)
}

// NewSessionManager creates a SessionManager rooted at baseDir using a boolean liveness check.
func NewSessionManager(baseDir string, isAlive func(int) bool) *SessionManager {
	if isAlive == nil {
		return NewSessionManagerWithIdentity(baseDir, ProcessIdentity)
	}
	return NewSessionManagerWithIdentity(baseDir, func(pid int) (string, bool) {
		if !isAlive(pid) {
			return "", false
		}
		return "", true
	})
}

// NewSessionManagerWithIdentity creates a SessionManager using an OS process identity check
// (such as creation timestamp) to defend against PID reuse after crashes.
func NewSessionManagerWithIdentity(baseDir string, procIdentity func(int) (string, bool)) *SessionManager {
	if procIdentity == nil {
		procIdentity = ProcessIdentity
	}
	return &SessionManager{
		baseDir:      baseDir,
		procIdentity: procIdentity,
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

// RecordManagedServer saves the PID (and process creation identity, if available) of a subrosa.exe child.
func (m *SessionManager) RecordManagedServer(pid int) error {
	if err := os.MkdirAll(m.baseDir, 0o700); err != nil {
		return err
	}
	id, _ := m.procIdentity(pid)
	payload := strconv.Itoa(pid)
	if id != "" {
		payload += ":" + id
	}
	return os.WriteFile(m.serverPIDPath(), []byte(payload), 0o600)
}

// ClearManagedServer removes server.pid (used when startup fails before the server becomes ready).
func (m *SessionManager) ClearManagedServer() {
	_ = os.Remove(m.serverPIDPath())
}

func (m *SessionManager) countLiveLocks() (int, error) {
	entries, err := os.ReadDir(m.locksDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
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
		_, alive := m.procIdentity(pid)
		if pErr != nil || pid <= 0 || !alive {
			_ = os.Remove(fullPath)
			continue
		}
		liveLocks++
	}
	return liveLocks, nil
}

// ClaimManagedServerShutdown prunes stale locks for dead PIDs and, when zero live window locks remain,
// claims and deletes server.pid, returning (serverPID, true, nil) ONLY if the managed server is still alive
// and its process identity matches what was recorded (preventing kills on reused PIDs).
func (m *SessionManager) ClaimManagedServerShutdown() (int, bool, error) {
	liveLocks, err := m.countLiveLocks()
	if err != nil {
		return 0, false, err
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

	trimmed := strings.TrimSpace(string(raw))
	pidPart, expectedID, _ := strings.Cut(trimmed, ":")
	serverPID, err := strconv.Atoi(strings.TrimSpace(pidPart))
	if err != nil || serverPID <= 0 {
		return 0, false, nil
	}

	actualID, alive := m.procIdentity(serverPID)
	if !alive {
		return 0, false, nil
	}
	if expectedID != "" && actualID != expectedID {
		return 0, false, nil
	}
	return serverPID, true, nil
}

// SweepOrphanProfiles removes leftover profile-* directories under baseDir when no live window locks remain.
func (m *SessionManager) SweepOrphanProfiles() {
	liveLocks, err := m.countLiveLocks()
	if err != nil || liveLocks > 0 {
		return
	}
	entries, err := os.ReadDir(m.baseDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), profilePrefix) {
			_ = os.RemoveAll(filepath.Join(m.baseDir, entry.Name()))
		}
	}
}

// CreateTempProfile creates a fresh ephemeral browser profile directory under baseDir.
func (m *SessionManager) CreateTempProfile() (string, error) {
	if err := os.MkdirAll(m.baseDir, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(m.baseDir, profilePrefix)
}

// RemoveTempProfile best-effort removes an ephemeral profile directory, retrying up to ~3 seconds
// to tolerate Chromium helper/Crashpad subprocesses releasing file handles right after window close.
func RemoveTempProfile(profileDir string) {
	if strings.TrimSpace(profileDir) == "" {
		return
	}
	for i := 0; i < 15; i++ {
		if err := os.RemoveAll(profileDir); err == nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

type healthPayload struct {
	Status string `json:"status"`
}

// CheckHealth performs a bounded HTTP GET probe against healthURL and verifies Subrosa's {"status":"ok"} JSON response.
func CheckHealth(ctx context.Context, client *http.Client, healthURL string) bool {
	if client == nil {
		client = NewLocalHTTPClient(350 * time.Millisecond)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil || resp.StatusCode != http.StatusOK {
		return false
	}
	var payload healthPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(payload.Status), "ok")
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

package launcher

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestResolveEndpoint(t *testing.T) {
	tests := []struct {
		name         string
		envAddr      string
		wantChildEnv string
		wantHealth   string
		wantApp      string
		wantErr      bool
	}{
		{
			name:         "empty defaults to loopback 8080",
			envAddr:      "",
			wantChildEnv: "127.0.0.1:8080",
			wantHealth:   "http://127.0.0.1:8080/api/health",
			wantApp:      "http://127.0.0.1:8080",
		},
		{
			name:         "wildcard port maps health/app to loopback",
			envAddr:      ":9090",
			wantChildEnv: ":9090",
			wantHealth:   "http://127.0.0.1:9090/api/health",
			wantApp:      "http://127.0.0.1:9090",
		},
		{
			name:         "0.0.0.0 maps health/app to loopback",
			envAddr:      "0.0.0.0:9091",
			wantChildEnv: "0.0.0.0:9091",
			wantHealth:   "http://127.0.0.1:9091/api/health",
			wantApp:      "http://127.0.0.1:9091",
		},
		{
			name:         "ipv6 wildcard maps health/app to loopback",
			envAddr:      "[::]:9092",
			wantChildEnv: "[::]:9092",
			wantHealth:   "http://127.0.0.1:9092/api/health",
			wantApp:      "http://127.0.0.1:9092",
		},
		{
			name:         "explicit loopback preserved",
			envAddr:      "127.0.0.1:8181",
			wantChildEnv: "127.0.0.1:8181",
			wantHealth:   "http://127.0.0.1:8181/api/health",
			wantApp:      "http://127.0.0.1:8181",
		},
		{
			name:    "invalid address returns error",
			envAddr: "badaddr",
			wantErr: true,
		},
		{
			name:    "out-of-range port returns error",
			envAddr: ":99999",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ep, err := ResolveEndpoint(tc.envAddr)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got nil (ep=%+v)", tc.envAddr, ep)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.envAddr, err)
			}
			if ep.ChildEnvAddr != tc.wantChildEnv {
				t.Errorf("ChildEnvAddr = %q, want %q", ep.ChildEnvAddr, tc.wantChildEnv)
			}
			if ep.HealthURL != tc.wantHealth {
				t.Errorf("HealthURL = %q, want %q", ep.HealthURL, tc.wantHealth)
			}
			if ep.AppURL != tc.wantApp {
				t.Errorf("AppURL = %q, want %q", ep.AppURL, tc.wantApp)
			}
		})
	}
}

func TestFindChromiumBrowserPriority(t *testing.T) {
	dir := t.TempDir()
	edgePath := filepath.Join(dir, "msedge.exe")
	chromePath := filepath.Join(dir, "chrome.exe")
	bravePath := filepath.Join(dir, "brave.exe")

	if err := os.WriteFile(chromePath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bravePath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Edge missing -> selects Chrome before Brave
	got, ok := FindChromiumBrowser([]string{edgePath, chromePath, bravePath}, os.Stat)
	if !ok || got != chromePath {
		t.Fatalf("got (%q, %v), want (%q, true)", got, ok, chromePath)
	}

	// Edge present -> selects Edge first
	if err := os.WriteFile(edgePath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, ok = FindChromiumBrowser([]string{edgePath, chromePath, bravePath}, os.Stat)
	if !ok || got != edgePath {
		t.Fatalf("got (%q, %v), want (%q, true)", got, ok, edgePath)
	}

	// None exist -> false
	got, ok = FindChromiumBrowser([]string{filepath.Join(dir, "missing.exe")}, os.Stat)
	if ok || got != "" {
		t.Fatalf("got (%q, %v), want (\"\", false)", got, ok)
	}
}

func TestSessionManagerMultiWindowAndStaleLockRecovery(t *testing.T) {
	alive := map[int]bool{
		101: true,
		102: true,
		103: false, // crashed stale window lock
		900: true,  // managed subrosa.exe server
	}
	mgr := NewSessionManager(t.TempDir(), func(pid int) bool {
		return alive[pid]
	})

	lock1, err := mgr.AcquireWindowLock(101)
	if err != nil {
		t.Fatalf("AcquireWindowLock(101): %v", err)
	}
	if err := mgr.RecordManagedServer(900); err != nil {
		t.Fatalf("RecordManagedServer(900): %v", err)
	}
	lock2, err := mgr.AcquireWindowLock(102)
	if err != nil {
		t.Fatalf("AcquireWindowLock(102): %v", err)
	}
	// Simulate stale lock left by a crashed window (pid 103)
	if _, err := mgr.AcquireWindowLock(103); err != nil {
		t.Fatalf("AcquireWindowLock(103): %v", err)
	}

	// Window 1 exits while Window 2 is still alive -> MUST keep server running
	if err := mgr.ReleaseWindowLock(lock1); err != nil {
		t.Fatalf("ReleaseWindowLock(101): %v", err)
	}
	alive[101] = false

	pid, stop, err := mgr.ClaimManagedServerShutdown()
	if err != nil {
		t.Fatalf("ClaimManagedServerShutdown while win2 alive: %v", err)
	}
	if stop || pid != 0 {
		t.Fatalf("expected server to stay running while win2 alive, got pid=%d stop=%v", pid, stop)
	}

	// Window 2 exits -> stale lock 103 must be pruned and managed server 900 stopped
	if err := mgr.ReleaseWindowLock(lock2); err != nil {
		t.Fatalf("ReleaseWindowLock(102): %v", err)
	}
	alive[102] = false

	pid, stop, err = mgr.ClaimManagedServerShutdown()
	if err != nil {
		t.Fatalf("ClaimManagedServerShutdown after all windows closed: %v", err)
	}
	if !stop || pid != 900 {
		t.Fatalf("expected (900, true), got (%d, %v)", pid, stop)
	}

	// Second call must be idempotent (server.pid already cleared)
	pid, stop, err = mgr.ClaimManagedServerShutdown()
	if err != nil {
		t.Fatalf("second ClaimManagedServerShutdown: %v", err)
	}
	if stop || pid != 0 {
		t.Fatalf("expected (0, false) on second call, got (%d, %v)", pid, stop)
	}
}

func TestSessionManagerDoesNotKillExternalServer(t *testing.T) {
	mgr := NewSessionManager(t.TempDir(), func(int) bool { return true })
	lock, err := mgr.AcquireWindowLock(201)
	if err != nil {
		t.Fatalf("AcquireWindowLock: %v", err)
	}
	if err := mgr.ReleaseWindowLock(lock); err != nil {
		t.Fatalf("ReleaseWindowLock: %v", err)
	}
	// Never called RecordManagedServer (server was started manually by user)
	pid, stop, err := mgr.ClaimManagedServerShutdown()
	if err != nil {
		t.Fatalf("ClaimManagedServerShutdown: %v", err)
	}
	if stop || pid != 0 {
		t.Fatalf("expected external server to be left untouched, got (%d, %v)", pid, stop)
	}
}

func TestWaitForHealthRetriesUntilReady(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := WaitForHealth(ctx, srv.Client(), srv.URL, 15*time.Millisecond); err != nil {
		t.Fatalf("WaitForHealth expected success after retries, got: %v", err)
	}
	if hits.Load() < 3 {
		t.Fatalf("expected >= 3 probes, got %d", hits.Load())
	}

	// Always-failing endpoint hits deadline
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer badSrv.Close()

	failCtx, failCancel := context.WithTimeout(context.Background(), 70*time.Millisecond)
	defer failCancel()

	if err := WaitForHealth(failCtx, badSrv.Client(), badSrv.URL, 15*time.Millisecond); err == nil {
		t.Fatalf("expected timeout error from always-503 server")
	}
}

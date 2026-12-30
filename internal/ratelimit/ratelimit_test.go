package ratelimit

import (
	"net/http"
	"strings"
	"testing"
)

func TestBlindFingerprintNoPlaintextIPAndDeterminism(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	bf := NewBlindFingerprint(key, false)

	ip := "203.0.113.42"
	roomA := "room-aaaa-1111-2222"
	roomB := "room-bbbb-3333-4444"

	k1 := bf.KeyForIP("join", roomA, ip)
	k2 := bf.KeyForIP("join", roomA, ip)
	kOtherRoom := bf.KeyForIP("join", roomB, ip)
	kOtherIP := bf.KeyForIP("join", roomA, "203.0.113.43")

	if k1 != k2 {
		t.Fatalf("expected deterministic key, got %q vs %q", k1, k2)
	}
	if strings.Contains(k1, ip) || strings.Contains(k1, roomA) {
		t.Fatalf("blind key leaked plaintext IP or roomID: %q", k1)
	}
	if k1 == kOtherRoom {
		t.Fatalf("different rooms must produce distinct blind keys")
	}
	if k1 == kOtherIP {
		t.Fatalf("different IPs must produce distinct blind keys")
	}
}

func TestExtractClientIPProxyTrust(t *testing.T) {
	req, _ := http.NewRequest(http.MethodPost, "/api/rooms/x/join", nil)
	req.RemoteAddr = "10.0.0.5:54321"
	// Left-most value could be client-spoofed; right-most is appended by the trusted proxy.
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 198.51.100.9")

	if got := ExtractClientIP(req, false); got != "10.0.0.5" {
		t.Fatalf("untrusted proxy: want 10.0.0.5, got %q", got)
	}
	if got := ExtractClientIP(req, true); got != "198.51.100.9" {
		t.Fatalf("trusted proxy right-most XFF: want 198.51.100.9, got %q", got)
	}

	// Proxy-overwritten X-Real-IP takes precedence over spoofable X-Forwarded-For.
	req.Header.Set("X-Real-IP", "203.0.113.77")
	if got := ExtractClientIP(req, true); got != "203.0.113.77" {
		t.Fatalf("trusted proxy X-Real-IP: want 203.0.113.77, got %q", got)
	}
}

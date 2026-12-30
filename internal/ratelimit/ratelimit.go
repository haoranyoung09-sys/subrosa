package ratelimit

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
)

// BlindFingerprint derives a one-way HMAC-SHA256 rate-limit key from a room ID
// and client IP so plaintext IP addresses are never stored in memory, Redis, or logs.
type BlindFingerprint struct {
	key        []byte
	trustProxy bool
}

// NewBlindFingerprint constructs a blinded client identifier using an ephemeral secret key.
func NewBlindFingerprint(key []byte, trustProxy bool) *BlindFingerprint {
	cp := make([]byte, len(key))
	copy(cp, key)
	return &BlindFingerprint{
		key:        cp,
		trustProxy: trustProxy,
	}
}

// KeyForRequest computes a blinded rate-limit key scoped to (scope, roomID, clientIP).
func (b *BlindFingerprint) KeyForRequest(r *http.Request, scope, roomID string) string {
	ip := ExtractClientIP(r, b.trustProxy)
	return b.KeyForIP(scope, roomID, ip)
}

// KeyForIP computes HMAC-SHA256(key, scope + "|" + roomID + "|" + normalizedIP).
func (b *BlindFingerprint) KeyForIP(scope, roomID, rawIP string) string {
	normalized := normalizeIP(rawIP)
	mac := hmac.New(sha256.New, b.key)
	mac.Write([]byte(scope))
	mac.Write([]byte{'|'})
	mac.Write([]byte(roomID))
	mac.Write([]byte{'|'})
	mac.Write([]byte(normalized))
	return hex.EncodeToString(mac.Sum(nil))
}

// ExtractClientIP determines the peer IP without ever persisting or logging it.
// When trustProxy is enabled (e.g., behind a single trusted reverse proxy like Caddy),
// X-Real-IP (overwritten by the proxy) is preferred, falling back to the right-most
// entry in X-Forwarded-For so clients cannot spoof earlier XFF entries to bypass rate limits.
func ExtractClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			if ip := parseValidIP(xri); ip != "" {
				return ip
			}
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				if ip := parseValidIP(parts[i]); ip != "" {
					return ip
				}
			}
		}
	}

	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil {
		return normalizeIP(host)
	}
	return normalizeIP(r.RemoteAddr)
}

func parseValidIP(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "[")
	raw = strings.TrimSuffix(raw, "]")
	if ip := net.ParseIP(raw); ip != nil {
		return ip.String()
	}
	return ""
}

func normalizeIP(raw string) string {
	if ip := parseValidIP(raw); ip != "" {
		return ip
	}
	return strings.TrimSpace(raw)
}

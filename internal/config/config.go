package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime settings for the Subrosa blind relay server.
type Config struct {
	Addr             string
	StoreBackend     string // "memory" or "redis"
	RedisAddr        string
	RedisPassword    string
	RedisDB          int
	TrustProxy       bool
	MaxMembersLimit  int
	MaxMessageBytes  int64
	MaxAuthFailures  int
	AuthCooldown     time.Duration
	JoinTicketTTL    time.Duration
	OnlineGraceTTL   time.Duration
	RateLimitHMACKey []byte
	AllowedOrigins   []string
	SilentLogs       bool
}

// Default returns privacy-first defaults suitable for local zero-dependency startup.
func Default() Config {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic("subrosa: failed to generate ephemeral rate-limit key: " + err.Error())
	}
	return Config{
		Addr:             ":8080",
		StoreBackend:     "memory",
		RedisAddr:        "",
		RedisPassword:    "",
		RedisDB:          0,
		TrustProxy:       false,
		MaxMembersLimit:  20,
		MaxMessageBytes:  4 * 1024 * 1024, // 4 MiB WS frame limit (covers 2 MiB padded image + base64 + JSON)
		MaxAuthFailures:  5,
		AuthCooldown:     5 * time.Minute,
		JoinTicketTTL:    30 * time.Second,
		OnlineGraceTTL:   10 * time.Minute,
		RateLimitHMACKey: key,
		SilentLogs:       true,
	}
}

// LoadFromEnv loads configuration from environment variables on top of defaults.
func LoadFromEnv() (Config, error) {
	cfg := Default()

	if v := strings.TrimSpace(os.Getenv("SUBROSA_ADDR")); v != "" {
		cfg.Addr = v
	}

	if v := strings.TrimSpace(os.Getenv("SUBROSA_REDIS_ADDR")); v != "" {
		cfg.RedisAddr = v
		cfg.StoreBackend = "redis"
	}

	if v := strings.TrimSpace(strings.ToLower(os.Getenv("SUBROSA_STORE"))); v != "" {
		switch v {
		case "memory", "redis":
			cfg.StoreBackend = v
		default:
			return cfg, fmt.Errorf("unsupported SUBROSA_STORE=%q (want memory or redis)", v)
		}
	}

	if cfg.StoreBackend == "redis" && cfg.RedisAddr == "" {
		return cfg, fmt.Errorf("SUBROSA_REDIS_ADDR must be set when SUBROSA_STORE=redis")
	}

	cfg.RedisPassword = os.Getenv("SUBROSA_REDIS_PASSWORD")

	if v := strings.TrimSpace(os.Getenv("SUBROSA_REDIS_DB")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return cfg, fmt.Errorf("invalid SUBROSA_REDIS_DB=%q", v)
		}
		cfg.RedisDB = n
	}

	if v := strings.TrimSpace(os.Getenv("SUBROSA_TRUST_PROXY")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return cfg, fmt.Errorf("invalid SUBROSA_TRUST_PROXY=%q", v)
		}
		cfg.TrustProxy = b
	}

	if v := strings.TrimSpace(os.Getenv("SUBROSA_AUTH_COOLDOWN_SEC")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return cfg, fmt.Errorf("invalid SUBROSA_AUTH_COOLDOWN_SEC=%q", v)
		}
		cfg.AuthCooldown = time.Duration(n) * time.Second
	}

	if v := strings.TrimSpace(os.Getenv("SUBROSA_RATELIMIT_KEY")); v != "" {
		b, err := hex.DecodeString(v)
		if err != nil || len(b) < 16 {
			return cfg, fmt.Errorf("SUBROSA_RATELIMIT_KEY must be hex-encoded (>= 16 bytes)")
		}
		cfg.RateLimitHMACKey = b
	}

	if v := strings.TrimSpace(os.Getenv("SUBROSA_ALLOWED_ORIGINS")); v != "" {
		parts := strings.Split(v, ",")
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "" {
				cfg.AllowedOrigins = append(cfg.AllowedOrigins, p)
			}
		}
	}

	return cfg, nil
}

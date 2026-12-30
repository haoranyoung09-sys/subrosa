package config

import (
	"testing"
	"time"
)

func clearSubrosaEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"SUBROSA_ADDR",
		"SUBROSA_STORE",
		"SUBROSA_REDIS_ADDR",
		"SUBROSA_REDIS_PASSWORD",
		"SUBROSA_REDIS_DB",
		"SUBROSA_TRUST_PROXY",
		"SUBROSA_AUTH_COOLDOWN_SEC",
		"SUBROSA_RATELIMIT_KEY",
		"SUBROSA_ALLOWED_ORIGINS",
	} {
		t.Setenv(k, "")
	}
}

func TestLoadFromEnvDefaultsAndOverrides(t *testing.T) {
	clearSubrosaEnv(t)

	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("default LoadFromEnv failed: %v", err)
	}
	if cfg.Addr != ":8080" || cfg.StoreBackend != "memory" || cfg.MaxAuthFailures != 5 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if len(cfg.RateLimitHMACKey) != 32 {
		t.Fatalf("expected 32-byte ephemeral HMAC key, got %d", len(cfg.RateLimitHMACKey))
	}

	// Setting SUBROSA_REDIS_ADDR auto-switches backend to redis
	t.Setenv("SUBROSA_ADDR", "127.0.0.1:9090")
	t.Setenv("SUBROSA_REDIS_ADDR", "127.0.0.1:6379")
	t.Setenv("SUBROSA_REDIS_PASSWORD", "secret-pass")
	t.Setenv("SUBROSA_REDIS_DB", "2")
	t.Setenv("SUBROSA_TRUST_PROXY", "true")
	t.Setenv("SUBROSA_AUTH_COOLDOWN_SEC", "45")
	t.Setenv("SUBROSA_RATELIMIT_KEY", "00112233445566778899aabbccddeeff")
	t.Setenv("SUBROSA_ALLOWED_ORIGINS", " https://a.example , https://b.example , ")

	cfg2, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("override LoadFromEnv failed: %v", err)
	}
	if cfg2.Addr != "127.0.0.1:9090" || cfg2.StoreBackend != "redis" || cfg2.RedisAddr != "127.0.0.1:6379" {
		t.Fatalf("unexpected redis overrides: %+v", cfg2)
	}
	if cfg2.RedisPassword != "secret-pass" || cfg2.RedisDB != 2 || !cfg2.TrustProxy {
		t.Fatalf("unexpected redis/proxy flags: %+v", cfg2)
	}
	if cfg2.AuthCooldown != 45*time.Second || len(cfg2.RateLimitHMACKey) != 16 {
		t.Fatalf("unexpected cooldown/key: %+v", cfg2)
	}
	if len(cfg2.AllowedOrigins) != 2 || cfg2.AllowedOrigins[0] != "https://a.example" || cfg2.AllowedOrigins[1] != "https://b.example" {
		t.Fatalf("unexpected AllowedOrigins: %+v", cfg2.AllowedOrigins)
	}

	// Explicit SUBROSA_STORE=memory overrides SUBROSA_REDIS_ADDR
	t.Setenv("SUBROSA_STORE", "memory")
	cfg3, err := LoadFromEnv()
	if err != nil || cfg3.StoreBackend != "memory" {
		t.Fatalf("expected explicit memory override, got backend=%q err=%v", cfg3.StoreBackend, err)
	}
}

func TestLoadFromEnvValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{"bad_store", map[string]string{"SUBROSA_STORE": "sqlite"}},
		{"redis_missing_addr", map[string]string{"SUBROSA_STORE": "redis"}},
		{"negative_redis_db", map[string]string{"SUBROSA_REDIS_DB": "-1"}},
		{"non_numeric_redis_db", map[string]string{"SUBROSA_REDIS_DB": "abc"}},
		{"bad_trust_proxy", map[string]string{"SUBROSA_TRUST_PROXY": "maybe"}},
		{"zero_cooldown", map[string]string{"SUBROSA_AUTH_COOLDOWN_SEC": "0"}},
		{"short_hmac_key", map[string]string{"SUBROSA_RATELIMIT_KEY": "deadbeef"}},
		{"non_hex_hmac_key", map[string]string{"SUBROSA_RATELIMIT_KEY": "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearSubrosaEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if _, err := LoadFromEnv(); err == nil {
				t.Fatalf("expected error for case %s, got nil", tc.name)
			}
		})
	}
}

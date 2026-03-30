package config

import (
	"flag"
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	Port          int
	SharedDir     string
	PSK           string
	TLSCert       string
	TLSKey        string
	RateLimit     float64
	MaxUploadSize int64
	SnippetMax    int
}

func Load() (*Config, error) {
	cfg := &Config{}

	flag.IntVar(&cfg.Port, "port", envInt("LX_PORT", 8443), "server port")
	flag.StringVar(&cfg.SharedDir, "shared-dir", envStr("LX_SHARED_DIR", ""), "path to shared directory (required)")
	flag.StringVar(&cfg.PSK, "psk", envStr("LX_PSK", ""), "pre-shared key for authentication (required)")
	flag.StringVar(&cfg.TLSCert, "tls-cert", envStr("LX_TLS_CERT", ""), "path to TLS certificate (auto-generated if empty)")
	flag.StringVar(&cfg.TLSKey, "tls-key", envStr("LX_TLS_KEY", ""), "path to TLS key (auto-generated if empty)")
	flag.Float64Var(&cfg.RateLimit, "rate-limit", envFloat("LX_RATE_LIMIT", 100), "requests per second per IP")
	flag.Int64Var(&cfg.MaxUploadSize, "max-upload", envInt64("LX_MAX_UPLOAD", 10<<30), "max upload size in bytes (default 10GB)")
	flag.IntVar(&cfg.SnippetMax, "snippet-max", envInt("LX_SNIPPET_MAX", 100), "max number of stored snippets")

	flag.Parse()

	if err := cfg.validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

func (c *Config) validate() error {
	if c.SharedDir == "" {
		return fmt.Errorf("--shared-dir is required")
	}

	info, err := os.Stat(c.SharedDir)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("shared directory does not exist: %s", c.SharedDir)
		}
		return fmt.Errorf("cannot access shared directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("shared path is not a directory: %s", c.SharedDir)
	}

	if c.PSK == "" {
		return fmt.Errorf("--psk is required")
	}
	if len(c.PSK) < 8 {
		return fmt.Errorf("PSK must be at least 8 characters")
	}

	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}

	if c.RateLimit <= 0 {
		return fmt.Errorf("rate limit must be positive")
	}

	if c.MaxUploadSize <= 0 {
		return fmt.Errorf("max upload size must be positive")
	}

	return nil
}

func envStr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func envInt64(key string, fallback int64) int64 {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	}
	return fallback
}

func envFloat(key string, fallback float64) float64 {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			return n
		}
	}
	return fallback
}

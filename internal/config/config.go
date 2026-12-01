// Package config reads the process environment into one struct, once.
//
// Nothing else in the program calls os.Getenv: a missing or malformed value is
// a boot failure, not a surprising default discovered in production.
package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the whole configuration surface of the binary.
type Config struct {
	Addr        string
	DBPath      string
	BaseURL     string // absolute, no trailing slash
	HashidsSalt string
	AdminToken  string // empty => the admin surface is not registered at all
	Dev         bool
	DisplayTZ   *time.Location
	LogLevel    slog.Level
}

// devSalt is used only when DEV=1 and HASHIDS_SALT is absent. It is a constant
// so that IDs stay stable across restarts while developing.
const devSalt = "dev-salt-do-not-deploy"

// Load reads and validates the environment.
func Load() (Config, error) {
	c := Config{
		Addr:        env("ADDR", ":8080"),
		DBPath:      env("DB_PATH", "./data/corner.db"),
		BaseURL:     strings.TrimRight(env("BASE_URL", ""), "/"),
		HashidsSalt: env("HASHIDS_SALT", ""),
		AdminToken:  env("ADMIN_TOKEN", ""),
		Dev:         envBool("DEV", false),
	}

	lvl, err := parseLevel(env("LOG_LEVEL", "info"))
	if err != nil {
		return Config{}, err
	}
	c.LogLevel = lvl

	tzName := env("DISPLAY_TZ", "Asia/Shanghai")
	tz, err := time.LoadLocation(tzName)
	if err != nil {
		return Config{}, fmt.Errorf("DISPLAY_TZ %q: %w", tzName, err)
	}
	c.DisplayTZ = tz

	// GeoIP is out of scope for v1. The flag name is frozen so that a future
	// implementation does not need a migration; pretending to support it now
	// would be worse than a loud boot error.
	if envBool("GEOIP", false) {
		return Config{}, fmt.Errorf("GEOIP=on is not implemented in v1")
	}

	if c.Dev {
		if c.BaseURL == "" {
			c.BaseURL = "http://localhost" + c.Addr
		}
		if c.HashidsSalt == "" {
			c.HashidsSalt = devSalt
		}
	}

	if c.BaseURL == "" {
		return Config{}, fmt.Errorf("BASE_URL is required (or set DEV=1)")
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || !u.IsAbs() || u.Host == "" {
		return Config{}, fmt.Errorf("BASE_URL must be an absolute URL, got %q", c.BaseURL)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return Config{}, fmt.Errorf("BASE_URL scheme must be http or https, got %q", u.Scheme)
	}

	if len(c.HashidsSalt) < 8 {
		return Config{}, fmt.Errorf("HASHIDS_SALT must be at least 8 characters (or set DEV=1)")
	}

	if c.Addr == "" {
		return Config{}, fmt.Errorf("ADDR must not be empty")
	}
	if c.DBPath == "" {
		return Config{}, fmt.Errorf("DB_PATH must not be empty")
	}

	return c, nil
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

func parseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("LOG_LEVEL must be debug|info|warn|error, got %q", s)
	}
}

package auth

import (
	"fmt"
	"strconv"
	"strings"
)

// Config is the auth part of symod's configuration, from the environment.
type Config struct {
	Enabled     bool
	SessionDays int
	// IngestKey, when set, is accepted on /v1/traces alongside the stored keys.
	IngestKey string
	// AdminUser and AdminPassword create the first account at startup when no
	// account exists. Ignored afterwards.
	AdminUser     string
	AdminPassword string
}

// ConfigFromEnv reads SYMOD_ENABLE_AUTH, SYMOD_SESSION_DAYS, SYMOD_INGEST_KEY,
// SYMOD_ADMIN_USER and SYMOD_ADMIN_PASSWORD.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	c := Config{SessionDays: 7}
	switch v := strings.ToLower(strings.TrimSpace(getenv("SYMOD_ENABLE_AUTH"))); v {
	case "", "false":
	case "true":
		c.Enabled = true
	default:
		return c, fmt.Errorf("SYMOD_ENABLE_AUTH must be true or false, got %q", v)
	}
	if v := strings.TrimSpace(getenv("SYMOD_SESSION_DAYS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 365 {
			return c, fmt.Errorf("SYMOD_SESSION_DAYS must be a number of days between 1 and 365, got %q", v)
		}
		c.SessionDays = n
	}
	c.IngestKey = strings.TrimSpace(getenv("SYMOD_INGEST_KEY"))
	if c.IngestKey != "" && len(c.IngestKey) < 20 {
		return c, fmt.Errorf("SYMOD_INGEST_KEY is too short: use at least 20 random characters")
	}
	c.AdminUser = strings.TrimSpace(getenv("SYMOD_ADMIN_USER"))
	c.AdminPassword = getenv("SYMOD_ADMIN_PASSWORD")
	if (c.AdminUser == "") != (c.AdminPassword == "") {
		return c, fmt.Errorf("set both SYMOD_ADMIN_USER and SYMOD_ADMIN_PASSWORD, or neither")
	}
	if c.AdminPassword != "" && len([]rune(c.AdminPassword)) < MinPasswordLen {
		return c, fmt.Errorf("SYMOD_ADMIN_PASSWORD must have at least %d characters", MinPasswordLen)
	}
	return c, nil
}

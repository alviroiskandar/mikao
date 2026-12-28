package config

import (
	"errors"
	"fmt"
	"net/url"
)

// Redis says how to reach Redis.
type Redis struct {
	// URL is of the form redis://host:6379, or empty to do without
	// Redis. It never holds a password.
	URL string
	// Password is empty if the server asks for none.
	Password Secret
}

func loadRedis(getenv func(string) string) (Redis, error) {
	r := Redis{URL: getenv("MIKAO_REDIS_URL")}
	if err := checkRedisURL(r.URL); err != nil {
		return Redis{}, fmt.Errorf("MIKAO_REDIS_URL: %w", err)
	}
	password, err := loadSecret(getenv, "MIKAO_REDIS_PASSWORD")
	if err != nil {
		return Redis{}, err
	}
	r.Password = password
	return r, nil
}

// checkRedisURL refuses a password for the same reasons as
// checkDatabaseURL, and does not quote the URL either.
func checkRedisURL(s string) error {
	if s == "" {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "redis" && u.Scheme != "rediss") || u.Hostname() == "" {
		return errors.New("not a URL like redis://host:6379")
	}
	if _, found := u.User.Password(); found || u.RawQuery != "" {
		return errors.New("must have neither a password nor parameters; " +
			"use MIKAO_REDIS_PASSWORD or MIKAO_REDIS_PASSWORD_FILE")
	}
	return nil
}

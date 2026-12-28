package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// Database says how to reach PostgreSQL.
type Database struct {
	// URL is a PostgreSQL connection URL. It never holds a password.
	URL string
	// Password is empty if the server asks for none.
	Password Secret
}

func loadDatabase(getenv func(string) string) (Database, error) {
	db := Database{URL: getenv("MIKAO_DATABASE_URL")}
	if err := checkDatabaseURL(db.URL); err != nil {
		return Database{}, fmt.Errorf("MIKAO_DATABASE_URL: %w", err)
	}
	password, err := loadSecret(getenv, "MIKAO_DATABASE_PASSWORD")
	if err != nil {
		return Database{}, err
	}
	db.Password = password
	return db, nil
}

// checkDatabaseURL refuses a URL with a password in it. Errors about the
// URL can then quote it, and there is one place less to leak from. Its
// own errors don't quote the URL, since that may hold a password.
func checkDatabaseURL(s string) error {
	if s == "" {
		return errors.New("not set")
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Opaque != "" {
		return errors.New("not a URL like postgres://user@host:5432/database")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return errors.New("malformed parameters")
	}
	_, found := u.User.Password()
	if found || query.Has("password") || query.Has("sslpassword") {
		return errors.New("must not contain a password; " +
			"use MIKAO_DATABASE_PASSWORD or MIKAO_DATABASE_PASSWORD_FILE")
	}
	return nil
}

// loadSecret reads a secret from the variable name, or from the file
// that the variable name_FILE names.
func loadSecret(getenv func(string) string, name string) (Secret, error) {
	value, path := getenv(name), getenv(name+"_FILE")
	if path == "" {
		return NewSecret(value), nil
	}
	if value != "" {
		return Secret{}, fmt.Errorf("%s and %s_FILE are both set", name, name)
	}
	content, err := os.ReadFile(path) //nolint:gosec // The path is the administrator's choice.
	if err != nil {
		return Secret{}, fmt.Errorf("%s_FILE: %w", name, err)
	}
	// Editors and echo end the line.
	value = strings.TrimRight(string(content), "\r\n")
	if value == "" {
		return Secret{}, fmt.Errorf("%s_FILE: %s is empty", name, path)
	}
	return NewSecret(value), nil
}

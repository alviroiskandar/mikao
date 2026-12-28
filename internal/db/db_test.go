package db_test

import (
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/dbtest"
)

func TestOpenErrorsHideThePassword(t *testing.T) {
	t.Parallel()
	const password = "hunter2"
	good := dbtest.Empty(t, "")
	for name, url := range map[string]string{
		"wrong password": good.URL,
		"bad parameter":  good.URL + "?sslmode=perhaps",
		"unreachable":    "postgres://postgres@127.0.0.1:1/postgres",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool, err := db.Open(t.Context(), config.Database{
				URL: url, Password: config.NewSecret(password),
			})
			if err == nil {
				pool.Close()
				t.Fatal("got no error")
			}
			if strings.Contains(err.Error(), password) {
				t.Errorf("the error shows the password: %v", err)
			}
		})
	}
}

// A password from the driver's own sources would hide a mistake in
// mikao's settings.
func TestOpenIgnoresTheDriversPassword(t *testing.T) {
	good := dbtest.Empty(t, "")
	t.Setenv("PGPASSWORD", good.Password.Reveal())
	pool, err := db.Open(t.Context(), config.Database{URL: good.URL})
	if err == nil {
		pool.Close()
		t.Fatal("connected with the password from PGPASSWORD")
	}
}

func TestOpenLimitsConnecting(t *testing.T) {
	t.Parallel()
	good := dbtest.Empty(t, "")
	for query, want := range map[string]time.Duration{
		"": 10 * time.Second, "?connect_timeout=3": 3 * time.Second,
	} {
		cfg := good
		cfg.URL += query
		pool, err := db.Open(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		if got := pool.Config().ConnConfig.ConnectTimeout; got != want {
			t.Errorf("with %q: got %v, want %v", query, got, want)
		}
		pool.Close()
	}
}

// sqlc.yaml maps the type uuid to the standard library's.
func TestUUIDs(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	ids := []uuid.UUID{uuid.NewV7(), uuid.NewV7()}
	var (
		id   uuid.UUID
		some *uuid.UUID
		none *uuid.UUID
		all  []uuid.UUID
		text string
	)
	err := pool.QueryRow(t.Context(),
		"SELECT $1::uuid, $1::uuid, $2::uuid, $3::uuid[], $1::uuid::text", ids[0], none, ids).
		Scan(&id, &some, &none, &all, &text)
	if err != nil {
		t.Fatal(err)
	}
	if id != ids[0] || some == nil || *some != ids[0] || none != nil ||
		!slices.Equal(all, ids) || text != ids[0].String() {
		t.Errorf("sent %v, got %v, %v, %v, %v, %v", ids, id, some, none, all, text)
	}
}

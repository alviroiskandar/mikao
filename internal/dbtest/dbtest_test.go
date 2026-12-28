package dbtest

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"mikao/internal/db"
)

func TestEachTestHasItsOwnDatabase(t *testing.T) {
	var names []string
	t.Run("use", func(t *testing.T) {
		pools := []*pgxpool.Pool{New(t), New(t)}
		for _, pool := range pools {
			if err := db.CheckSchema(t.Context(), pool); err != nil {
				t.Error(err)
			}
			// Fails if the other one is the same database.
			if _, err := pool.Exec(t.Context(), "CREATE TABLE mine ()"); err != nil {
				t.Error(err)
			}
			var name string
			if err := pool.QueryRow(t.Context(), "SELECT current_database()").Scan(&name); err != nil {
				t.Fatal(err)
			}
			names = append(names, name)
		}
	})

	admin, err := server()
	if err != nil {
		t.Fatal(err)
	}
	var left int
	err = admin.QueryRow(t.Context(), "SELECT count(*) FROM pg_database WHERE datname = ANY($1)", names).Scan(&left)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || left != 0 {
		t.Errorf("%d of the databases %v are left", left, names)
	}
}

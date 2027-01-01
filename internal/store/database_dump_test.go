package store

import (
	"testing"

	"github.com/emberr-app/emberr-server/internal/testutil"
)

func TestTablesDumpedWithoutRowsExist(t *testing.T) {
	pool := testutil.OpenTestDatabase(t)
	runMigration(t, "up", newTestMigrator(t, pool).Up)

	for _, table := range tablesDumpedWithoutRows {
		var exists bool
		if err := pool.QueryRow(t.Context(), `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&exists); err != nil {
			t.Fatalf("look for table %s: %v", table, err)
		}
		if !exists {
			t.Errorf("table %s doesn't exist, so pg_dump would ignore it and its renamed table would be backed up with its rows", table)
		}
	}
}

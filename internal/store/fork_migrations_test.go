package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// TestRenameForkMigrations verifies installs deployed from the fork before the
// upstream sync keep their applied markers after upstream claimed 0073..0077.
func TestRenameForkMigrations(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "fork.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE schema_migrations(version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"0072_product_release_previews", "0073_project_tags", "0074_run_concurrency_settings"} {
		if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES(?, 'old')`, version); err != nil {
			t.Fatal(err)
		}
	}
	s := &Store{DB: db, Dialect: SQLite}
	if err := s.renameForkMigrations(); err != nil {
		t.Fatal(err)
	}
	if err := s.renameForkMigrations(); err != nil {
		t.Fatal("second rename must be idempotent:", err)
	}
	var old, renamed int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version IN ('0073_project_tags','0074_run_concurrency_settings')`).Scan(&old); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version IN ('0078_project_tags','0079_run_concurrency_settings')`).Scan(&renamed); err != nil {
		t.Fatal(err)
	}
	if old != 0 || renamed != 2 {
		t.Fatalf("old=%d renamed=%d", old, renamed)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil || count != 3 {
		t.Fatalf("count=%d err=%v", count, err)
	}
}

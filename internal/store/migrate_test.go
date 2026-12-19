package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// A database made before experiments (no experiment and item columns) opens,
// gets the columns, and its index.
func TestMigrateExperimentColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "symod.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"DROP INDEX traces_experiment",
		"ALTER TABLE traces DROP COLUMN experiment", "ALTER TABLE traces DROP COLUMN item",
		"ALTER TABLE spans DROP COLUMN experiment", "ALTER TABLE spans DROP COLUMN item",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatalf("open old database: %v", err)
	}
	defer s.Close()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM pragma_index_list('traces') WHERE name = 'traces_experiment'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("index: %d %v", n, err)
	}
	if _, _, err := s.ListExperiments(context.Background(), ExperimentFilter{}); err != nil {
		t.Error(err)
	}
}

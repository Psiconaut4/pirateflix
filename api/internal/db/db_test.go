package db

import (
	"strings"
	"testing"
)

func TestSplitStatements(t *testing.T) {
	sql := "-- comentário com ; ponto e vírgula\nCREATE TABLE a (x INT);\n\n-- outro\nCREATE INDEX i ON a (x);\n"
	got := SplitStatements(sql)
	if len(got) != 2 || !strings.HasPrefix(got[0], "CREATE TABLE a") || !strings.HasPrefix(got[1], "CREATE INDEX i") {
		t.Errorf("divisão errada: %q", got)
	}
}

func TestMigrationInicialSplit(t *testing.T) {
	raw, err := migrationsFS.ReadFile("migrations/001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	stmts := SplitStatements(string(raw))
	if len(stmts) < 8 {
		t.Errorf("poucas instruções: %d", len(stmts))
	}
	for _, s := range stmts {
		if !strings.HasPrefix(s, "CREATE ") {
			t.Errorf("instrução inesperada: %.40q", s)
		}
	}
}

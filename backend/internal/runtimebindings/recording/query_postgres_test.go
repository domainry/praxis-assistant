package recording

import (
	"context"
	"database/sql"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type queryTestDatabase struct {
	*sql.Tx
}

func openQueryTestDatabase(t *testing.T) queryTestDatabase {
	t.Helper()
	const dsnFile = "../../../../data/postgres/.runtime-dsn"
	content, err := os.ReadFile(dsnFile)
	if err != nil {
		t.Fatal("query tests require the local PostgreSQL connection file data/postgres/.runtime-dsn")
	}
	dsn := strings.TrimSpace(string(content))
	if dsn == "" {
		t.Fatal("local PostgreSQL connection file is empty")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal("invalid local PostgreSQL connection configuration")
	}
	t.Cleanup(func() { _ = db.Close() })
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal("could not begin a transaction on the local PostgreSQL database")
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	// Resolve fixture tables only in this connection's temporary schema.
	if _, err := tx.ExecContext(t.Context(), "SET LOCAL search_path TO pg_temp"); err != nil {
		t.Fatal(err)
	}
	return queryTestDatabase{Tx: tx}
}

var objectSQLParameter = regexp.MustCompile(`:([a-z_][a-z0-9_]*)`)

func (db queryTestDatabase) QueryContext(ctx context.Context, query string, args ...sql.NamedArg) (*sql.Rows, error) {
	return db.Tx.QueryContext(ctx, objectSQLParameter.ReplaceAllString(query, "@$1"), queryTestArguments(args))
}

func (db queryTestDatabase) QueryRowContext(ctx context.Context, query string, args ...sql.NamedArg) *sql.Row {
	return db.Tx.QueryRowContext(ctx, objectSQLParameter.ReplaceAllString(query, "@$1"), queryTestArguments(args))
}

func queryTestArguments(args []sql.NamedArg) pgx.StrictNamedArgs {
	params := make(pgx.StrictNamedArgs, len(args))
	for _, arg := range args {
		params[arg.Name] = arg.Value
	}
	return params
}

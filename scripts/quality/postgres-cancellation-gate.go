// Command postgres-cancellation-gate exercises Recorder's PostgreSQL write
// profile against the local database. Probe tables are temporary.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	ormpostgres "github.com/domainry/domainry-orm/postgres"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	dsnFile := os.Getenv("DATABASE_DSN_FILE")
	if dsnFile == "" {
		dsnFile = "../data/postgres/.runtime-dsn"
	}
	content, err := os.ReadFile(dsnFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "无法读取 PostgreSQL DSN 文件。")
		os.Exit(1)
	}
	if err := verifyPostgresWrites(strings.TrimSpace(string(content))); err != nil {
		fmt.Fprintln(os.Stderr, "PostgreSQL 写事务验收失败。", err)
		os.Exit(1)
	}
	fmt.Println("PostgreSQL writes passed: canceled transaction, deferred foreign key, subsequent commit")
}

func verifyPostgresWrites(dsn string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return errors.New("数据库配置无效。")
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		return errors.New("数据库不可达。")
	}

	profile := ormpostgres.NewProfile()
	writeCtx, cancelWrite := context.WithCancel(ctx)
	defer cancelWrite()
	canceled, err := profile.BeginWrite(writeCtx, db)
	if err != nil {
		return errors.New("无法开启取消测试事务。")
	}
	if _, err := canceled.ExecContext(writeCtx, "CREATE TEMP TABLE recorder_cancel_probe (id integer)"); err != nil {
		_ = canceled.Rollback(ctx)
		return errors.New("无法写入取消测试事务。")
	}
	cancelWrite()
	if err := canceled.Commit(writeCtx); !errors.Is(err, context.Canceled) && !errors.Is(err, sql.ErrTxDone) {
		return errors.New("已取消的事务出现了意外提交结果。")
	}

	failed, err := profile.BeginWrite(ctx, db)
	if err != nil {
		return errors.New("取消之后无法开启下一笔写事务。")
	}
	defer failed.Rollback(ctx)
	for _, statement := range []string{
		"CREATE TEMP TABLE recorder_cancel_probe (id integer PRIMARY KEY) ON COMMIT DROP",
		"CREATE TEMP TABLE recorder_constraint_probe (id integer REFERENCES recorder_cancel_probe (id) DEFERRABLE INITIALLY DEFERRED) ON COMMIT DROP",
		"INSERT INTO recorder_constraint_probe VALUES (3)",
	} {
		if _, err := failed.ExecContext(ctx, statement); err != nil {
			return errors.New("无法准备延期约束测试。")
		}
	}
	var constraint *pgconn.PgError
	if err := failed.Commit(ctx); !errors.As(err, &constraint) || constraint.Code != "23503" {
		return errors.New("未收到预期的外键约束错误。")
	}

	next, err := profile.BeginWrite(ctx, db)
	if err != nil {
		return errors.New("约束失败之后无法开启下一笔写事务。")
	}
	defer next.Rollback(ctx)
	if _, err := next.ExecContext(ctx, "CREATE TEMP TABLE recorder_cancel_probe (id integer PRIMARY KEY) ON COMMIT DROP"); err != nil {
		return errors.New("前一笔失败事务没有清理测试表。")
	}
	if _, err := next.ExecContext(ctx, "INSERT INTO recorder_cancel_probe VALUES (2)"); err != nil {
		return errors.New("后续事务无法写入。")
	}
	if err := next.Commit(ctx); err != nil {
		return errors.New("后续写事务无法提交。")
	}
	return nil
}

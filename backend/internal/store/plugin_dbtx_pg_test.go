package store

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"dragz-admin/backend/internal/pkg/ctxkey"
)

// TestPluginDBTXContractAgainstPostgres freezes the store.DBTX contract that
// independently delivered plugin repositories depend on (design 5.4):
//
//   - a query bound with store.DBTX(ctx, db) runs on the transaction stored on
//     ctx, so it sees app.tenant_id / app.rls_bypass and the same backend PID;
//   - without that transaction it falls back to the pool with no tenant
//     session, which under FORCE RLS fails closed (zero rows);
//   - a nested transaction opened from a context carrying a tx becomes a
//     savepoint on the same connection: rollback undoes only the inner work.
//
// Skipped unless DRAGZ_VERIFY_DSN points at a disposable database. verify-rls.sh
// runs it as the non-superuser application role so the RLS assertions execute.
func TestPluginDBTXContractAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping the store.DBTX contract test")
	}
	db, err := OpenPostgres(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Discover whether this connection bypasses RLS. CI's plain go test job
	// connects as the database owner/superuser, where policies do not apply;
	// verify-rls.sh connects as dragz_app (NOSUPERUSER NOBYPASSRLS).
	bypasses, role, err := RoleBypassesRLS(ctx, db)
	if err != nil {
		t.Fatalf("check role: %v", err)
	}

	const probeSchema = "plugin_dbtx_probe"
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS `+probeSchema+` CASCADE`); err != nil {
		t.Fatalf("drop stale schema: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE SCHEMA `+probeSchema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DROP SCHEMA IF EXISTS `+probeSchema+` CASCADE`)
	})
	for _, statement := range []string{
		`CREATE TABLE ` + probeSchema + `.items (id BIGSERIAL PRIMARY KEY, tenant_id BIGINT NOT NULL, label TEXT NOT NULL)`,
		`INSERT INTO ` + probeSchema + `.items (tenant_id, label) VALUES (7, 'seven-a'), (8, 'eight-a')`,
		`ALTER TABLE ` + probeSchema + `.items ENABLE ROW LEVEL SECURITY`,
		`ALTER TABLE ` + probeSchema + `.items FORCE ROW LEVEL SECURITY`,
		`CREATE POLICY tenant_isolation ON ` + probeSchema + `.items
		   USING (tenant_id = current_setting('app.tenant_id', true)::bigint)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("prepare probe (%s): %v", statement, err)
		}
	}

	tenantCtx := ctxkey.WithTenantID(ctx, 7)
	tx, err := db.BeginTx(tenantCtx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	ctxTx := ctxkey.WithTx(tenantCtx, tx.Tx)

	// 1. DBTX routes through the context transaction and sees the session.
	var sessionTenant, txPID string
	if err := DBTX(ctxTx, db).QueryRowContext(ctxTx, `SELECT current_setting('app.tenant_id', true)`).Scan(&sessionTenant); err != nil {
		t.Fatalf("read session tenant: %v", err)
	}
	if sessionTenant != "7" {
		t.Fatalf("session tenant = %q, want 7", sessionTenant)
	}
	if err := DBTX(ctxTx, db).QueryRowContext(ctxTx, `SELECT pg_backend_pid()::text`).Scan(&txPID); err != nil {
		t.Fatalf("read tx pid: %v", err)
	}
	var poolPID string
	if err := DBTX(ctx, db).QueryRowContext(ctx, `SELECT pg_backend_pid()::text`).Scan(&poolPID); err != nil {
		t.Fatalf("read pool pid: %v", err)
	}
	// The pool query may land on the same idle connection, so only the RLS
	// result below is authoritative; the session variable check is exact.
	var poolTenant string
	if err := DBTX(ctx, db).QueryRowContext(ctx, `SELECT COALESCE(current_setting('app.tenant_id', true), '')`).Scan(&poolTenant); err != nil {
		t.Fatalf("read pool session: %v", err)
	}
	if poolTenant == "7" {
		t.Fatalf("pool query must not inherit tenant session (pid %s tx %s)", poolPID, txPID)
	}

	// 2. Inside the tenant transaction the policy shows only tenant 7.
	var inTxCount int
	if err := DBTX(ctxTx, db).QueryRowContext(ctxTx, `SELECT count(*) FROM `+probeSchema+`.items`).Scan(&inTxCount); err != nil {
		t.Fatalf("count in tx: %v", err)
	}
	if bypasses {
		if inTxCount != 2 {
			t.Fatalf("bypass role count in tx = %d, want 2", inTxCount)
		}
		t.Logf("role %q bypasses RLS; RLS row filtering assertions are covered by verify-rls.sh", role)
	} else if inTxCount != 1 {
		t.Fatalf("tenant 7 sees %d rows, want 1", inTxCount)
	}

	// 3. A pool query with no tenant session fails closed under FORCE RLS.
	var poolCount int
	if err := DBTX(ctx, db).QueryRowContext(ctx, `SELECT count(*) FROM `+probeSchema+`.items`).Scan(&poolCount); err != nil {
		// The app role may also fail with a permission/policy error; that is
		// fail-closed too.
		if !strings.Contains(err.Error(), "row-level security") {
			t.Fatalf("count outside tx: %v", err)
		}
	} else if !bypasses && poolCount != 0 {
		t.Fatalf("pool query without tenant session saw %d rows, want 0", poolCount)
	}

	// 4. Nested transaction: rollback only undoes the savepoint's rows.
	nested, err := db.BeginTx(ctxTx, nil)
	if err != nil {
		t.Fatalf("begin nested: %v", err)
	}
	nestedCtx := ctxkey.WithTx(ctxTx, nested.Tx)
	if _, err := DBTX(nestedCtx, db).ExecContext(nestedCtx, `INSERT INTO `+probeSchema+`.items (tenant_id, label) VALUES (7, 'nested-rollback')`); err != nil {
		t.Fatalf("insert nested: %v", err)
	}
	if err := nested.Rollback(); err != nil {
		t.Fatalf("rollback nested: %v", err)
	}
	var afterRollback int
	if err := DBTX(ctxTx, db).QueryRowContext(ctxTx, `SELECT count(*) FROM `+probeSchema+`.items WHERE label = 'nested-rollback'`).Scan(&afterRollback); err != nil {
		t.Fatalf("count after nested rollback: %v", err)
	}
	if afterRollback != 0 {
		t.Fatalf("nested rollback left %d rows", afterRollback)
	}
	nestedCommit, err := db.BeginTx(ctxTx, nil)
	if err != nil {
		t.Fatalf("begin nested commit: %v", err)
	}
	nestedCommitCtx := ctxkey.WithTx(ctxTx, nestedCommit.Tx)
	if _, err := DBTX(nestedCommitCtx, db).ExecContext(nestedCommitCtx, `INSERT INTO `+probeSchema+`.items (tenant_id, label) VALUES (7, 'nested-commit')`); err != nil {
		t.Fatalf("insert nested commit: %v", err)
	}
	if err := nestedCommit.Commit(); err != nil {
		t.Fatalf("commit nested: %v", err)
	}
	var afterCommit int
	if err := DBTX(ctxTx, db).QueryRowContext(ctxTx, `SELECT count(*) FROM `+probeSchema+`.items WHERE label = 'nested-commit'`).Scan(&afterCommit); err != nil {
		t.Fatalf("count after nested commit: %v", err)
	}
	if afterCommit != 1 {
		t.Fatalf("nested commit rows = %d, want 1", afterCommit)
	}
}

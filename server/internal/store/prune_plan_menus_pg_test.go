package store

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestPruneStalePlanMenusKeepsHiddenPluginPagesAgainstPostgres pins the
// edition-switch contract: ConvergePluginMenus soft deletes plugin menus that
// are not compiled into the binary, and the plan bindings pointing at those
// pages must survive so switching full -> core -> full leaves tenants' plans
// intact. Retired buttons and core menus are still pruned.
//
// Skipped unless DRAGZ_VERIFY_DSN points at a disposable database.
func TestPruneStalePlanMenusKeepsHiddenPluginPagesAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping the plan menu pruning test")
	}

	db, err := OpenPostgres(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()

	setupMenuProbe(t, ctx, tx, "prune_plan_menu_probe")

	insert := func(typ, code, pluginID string, deleted bool) int64 {
		t.Helper()
		var id int64
		if err := tx.QueryRowContext(ctx,
			`INSERT INTO sys_menu (type, name, code, plugin_id, deleted_at)
			 VALUES ($1, $2, $2, $3, CASE WHEN $4 THEN NOW() ELSE NULL END)
			 RETURNING id`,
			typ, code, pluginID, deleted,
		).Scan(&id); err != nil {
			t.Fatalf("insert %s: %v", code, err)
		}
		return id
	}

	livePage := insert("page", "live_page", "", false)
	coreRetired := insert("page", "core_retired", "", true)
	pluginPage := insert("page", "plugin_page", "probe", true)
	pluginDir := insert("directory", "plugin_dir", "probe", true)
	pluginButton := insert("button", "probe:do", "probe", true)

	for _, id := range []int64{livePage, coreRetired, pluginPage, pluginDir, pluginButton} {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO sys_plan_menu (plan_id, menu_id) VALUES (1, $1)`, id,
		); err != nil {
			t.Fatalf("bind menu %d: %v", id, err)
		}
	}

	if err := pruneStalePlanMenus(ctx, tx); err != nil {
		t.Fatalf("prune: %v", err)
	}

	rows, err := tx.QueryContext(ctx, `SELECT menu_id FROM sys_plan_menu WHERE plan_id = 1`)
	if err != nil {
		t.Fatalf("read bindings: %v", err)
	}
	defer rows.Close()
	kept := make(map[int64]bool)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan binding: %v", err)
		}
		kept[id] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate bindings: %v", err)
	}

	if !kept[livePage] {
		t.Fatal("live page binding was pruned")
	}
	if !kept[pluginPage] || !kept[pluginDir] {
		t.Fatalf("hidden plugin page/directory bindings were pruned: %v", kept)
	}
	if kept[coreRetired] {
		t.Fatal("tombstoned core menu binding survived")
	}
	if kept[pluginButton] {
		t.Fatal("retired plugin button binding survived")
	}
}

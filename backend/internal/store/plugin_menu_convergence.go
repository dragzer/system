package store

import (
	"context"
	"fmt"

	"github.com/lib/pq"

	"dragz-admin/backend/internal/pkg/ctxkey"
)

// ConvergePluginMenus hides menus that belong to plugins not compiled into the
// current binary, and hands legacy core-seeded rows (e.g. system_notice) to
// their plugin owner.
//
// Unlike SyncPluginMenus retirement, this never prunes sys_plan_menu: plan
// bindings and sys_role_menu grants are preserved while the plugin is absent,
// so a later full build revives the same rows and gets its grants back. Rows
// are soft-deleted, which the menu queries already exclude; the owning
// plugin's SyncPluginMenus revives them in place by code.
//
// compiled lists the plugin IDs compiled into this binary. legacy maps a menu
// code to the plugin ID that owns it (must match the plugin's own
// adoptLegacyMenuSQL literal).
func (r *PluginRepository) ConvergePluginMenus(ctx context.Context, compiled []string, legacy map[string]string) error {
	ctx = ctxkey.WithRLSBypass(ctx, true)
	compiledSet := make(map[string]bool, len(compiled))
	for _, id := range compiled {
		compiledSet[id] = true
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for code, owner := range legacy {
		if owner == "" {
			continue
		}
		query := sqlQuery("convergePluginMenusHideLegacy")
		if compiledSet[owner] {
			// Compiled: adopt ownership only. sys_plugin.enabled then decides
			// visibility, and SyncPluginMenus keeps the row in step.
			query = sqlQuery("convergePluginMenusAdoptLegacy")
		}
		if _, err := tx.ExecContext(ctx, query, owner, code); err != nil {
			return fmt.Errorf("converge legacy menu %q: %w", code, err)
		}
	}

	rows, err := tx.QueryContext(ctx, sqlQuery("convergePluginMenusListUncompiled"), pq.Array(compiled))
	if err != nil {
		return fmt.Errorf("list menus of uncompiled plugins: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, sqlQuery("convergePluginMenusHideRow"), id); err != nil {
			return fmt.Errorf("hide menu %d of uncompiled plugin: %w", id, err)
		}
	}
	return tx.Commit()
}

package runner

import (
	"context"
	"fmt"
	"sync"

	"dragz-admin/backend/internal/store"
)

// PluginStatus answers whether a compiled plugin is effectively enabled in
// jobs-runner. It is intentionally a narrow read-only view: jobs-runner does
// not construct plugincenter.Service (which owns migrations/menus and whose
// Enabled is fail-open before the first reload).
type PluginStatus interface {
	Enabled(pluginID string) bool
}

// PluginStateLoader loads sys_plugin.enabled for the plugins compiled into
// this binary. Unknown or uncompiled plugins are always disabled, matching the
// "compiled registry ∩ DB enabled" rule.
type PluginStateLoader struct {
	db       *store.DB
	compiled map[string]bool
	mu       sync.RWMutex
	enabled  map[string]bool
}

// NewPluginStateLoader binds the loader to the database and the plugin IDs
// compiled into this binary.
func NewPluginStateLoader(db *store.DB, compiled []string) *PluginStateLoader {
	set := make(map[string]bool, len(compiled))
	for _, id := range compiled {
		set[id] = true
	}
	return &PluginStateLoader{db: db, compiled: set, enabled: make(map[string]bool)}
}

// Load refreshes the enabled snapshot synchronously. It must succeed before
// the scheduler starts so a stale or fail-open snapshot is never used.
func (l *PluginStateLoader) Load(ctx context.Context) error {
	if l == nil || l.db == nil {
		return fmt.Errorf("plugin state loader has no database")
	}
	rows, err := l.db.QueryContext(ctx, `SELECT plugin_id, enabled FROM sys_plugin`)
	if err != nil {
		return fmt.Errorf("read sys_plugin: %w", err)
	}
	defer rows.Close()
	next := make(map[string]bool, len(l.compiled))
	for rows.Next() {
		var id string
		var enabled bool
		if err := rows.Scan(&id, &enabled); err != nil {
			return err
		}
		// Only compiled plugins can be live; historical rows for plugins that
		// are not in this binary are ignored without being modified.
		if l.compiled[id] {
			next[id] = enabled
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	l.mu.Lock()
	l.enabled = next
	l.mu.Unlock()
	return nil
}

// Enabled reports whether pluginID is compiled in and currently enabled.
func (l *PluginStateLoader) Enabled(pluginID string) bool {
	if l == nil {
		return false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	if !l.compiled[pluginID] {
		return false
	}
	return l.enabled[pluginID]
}

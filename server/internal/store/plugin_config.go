package store

import (
	"context"
	"database/sql"
	"errors"
)

// ConfigValues reads platform sys_config values for the requested keys.
// Missing keys are omitted so a plugin that has not been installed yet simply
// has no selection. Lives next to the plugin catalog implementation because
// pluginstate.Info surfaces plugin-owned config selections.
func (r *PluginRepository) ConfigValues(ctx context.Context, keys []string) (map[string]string, error) {
	values := make(map[string]string, len(keys))
	for _, key := range keys {
		value, err := r.queries.GetConfigValue(ctx, key)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		values[key] = value
	}
	return values, nil
}

package store

import (
	"context"
	"encoding/json"
	"fmt"

	"dragz-admin/backend/internal/pkg/ctxkey"
)

// ScheduledJobSeed is one job declaration projected onto the neutral shape the
// store persists. It exists so this package does not import internal/jobs
// (jobs imports store). The insert is "insert when no live row with the same
// handler exists": an administrator's cron/payload/switch edits are never
// overwritten, and rows of disabled or uncompiled plugins stay untouched.
type ScheduledJobSeed struct {
	Handler          string
	PluginID         string
	Name             string
	CronExpression   string
	Payload          json.RawMessage
	TimeoutSeconds   int
	MaxRetries       int
	EnabledByDefault bool
}

// SyncScheduledJobSeeds inserts the default row of every declared job that has
// no live row yet. It runs under the startup migration lock (and under the
// toggle lock on Enable), inside one transaction so a crash cannot leave half
// the declarations seeded.
func (r *PluginRepository) SyncScheduledJobSeeds(ctx context.Context, seeds []ScheduledJobSeed) error {
	if len(seeds) == 0 {
		return nil
	}
	ctx = ctxkey.WithRLSBypass(ctx, true)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("seed scheduled jobs: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, seed := range seeds {
		payload := seed.Payload
		if len(payload) == 0 {
			payload = json.RawMessage(`{}`)
		}
		if _, err := tx.ExecContext(ctx, sqlQuery("SyncScheduledJobSeedInsert"),
			seed.Name, seed.Handler, seed.PluginID, seed.CronExpression, string(payload),
			seed.TimeoutSeconds, seed.MaxRetries, seed.EnabledByDefault,
		); err != nil {
			return fmt.Errorf("seed scheduled job %q: %w", seed.Handler, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit scheduled job seeds: %w", err)
	}
	return nil
}

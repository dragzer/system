package notice

import (
	"context"
	"encoding/json"
	"fmt"

	"dragz-admin/backend/internal/jobs"
	"dragz-admin/backend/internal/pkg/ctxkey"
)

// noticePublishAllowedSQL is the last line of defence inside the job
// transaction: the row-level scheduler filter already checked the compiled
// registry and plugin state, but jobs-runner may race a disable/uninstall. The
// to_regclass guard keeps the job harmless if the plugin dropped its table.
const noticePublishAllowedSQL = `SELECT COALESCE((SELECT enabled FROM sys_plugin WHERE plugin_id = 'notice'), FALSE)
       AND to_regclass('public.sys_notice') IS NOT NULL`

// noticePublishDueSQL promotes due drafts. published_by falls back to the
// author: the publish is system-triggered, but recipients still expect someone
// in the 发布人 column. notified_at is cleared so the admin-api Runner delivers
// the notice on its next 30s tick.
const noticePublishDueSQL = `UPDATE sys_notice
      SET status = 'published', published_by = created_by,
          notified_at = NULL, updated_by = created_by
      WHERE id IN (
        SELECT id FROM sys_notice
        WHERE deleted_at IS NULL AND status = 'draft'
          AND publish_at IS NOT NULL AND publish_at <= NOW()
        LIMIT 1000
      )`

// Jobs implements plugin.Jobber. The kernel fills PluginID from Meta.ID.
func (Plugin) Jobs() []jobs.JobDefinition {
	return []jobs.JobDefinition{{
		Handler:          "notice.publish_due",
		NameZH:           "自动发布到期公告",
		NameEN:           "Publish due notices",
		Cron:             "* * * * *",
		Payload:          json.RawMessage(`{}`),
		TimeoutSeconds:   60,
		MaxRetries:       1,
		EnabledByDefault: true,
		Run:              publishDueNotices,
	}}
}

func publishDueNotices(ctx context.Context, env jobs.JobEnv, _ jobs.JobInvocation) (string, error) {
	if env.DB == nil {
		return "", fmt.Errorf("notice.publish_due: database handle is required")
	}
	tx, err := env.DB.BeginTx(ctxkey.WithRLSBypass(ctx, true), nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	var allowed bool
	if err := tx.QueryRowContext(ctx, noticePublishAllowedSQL).Scan(&allowed); err != nil {
		return "", err
	}
	if !allowed {
		if err := tx.Commit(); err != nil {
			return "", err
		}
		return "notice plugin unavailable, skipped", nil
	}
	result, err := tx.ExecContext(ctx, noticePublishDueSQL)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("affected %d records", count), nil
}

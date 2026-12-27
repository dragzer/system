-- name: SyncScheduledJobSeedInsert
INSERT INTO sys_scheduled_job
  (name, handler, plugin_id, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT $1, $2, $3, $4, $5::jsonb, $6, $7, $8,
  CASE WHEN $8 THEN NOW() + INTERVAL '1 minute' ELSE NULL END
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = $2 AND deleted_at IS NULL
)

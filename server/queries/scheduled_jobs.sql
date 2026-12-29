-- name: SyncScheduledJobSeed :exec
INSERT INTO sys_scheduled_job
  (name, handler, plugin_id, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT sqlc.arg(name)::varchar(128), sqlc.arg(handler)::varchar(128), sqlc.arg(plugin_id)::varchar(16),
  sqlc.arg(cron_expression)::varchar(128), sqlc.arg(payload)::jsonb,
  sqlc.arg(timeout_seconds)::int, sqlc.arg(max_retries)::int, sqlc.arg(enabled)::boolean,
  CASE WHEN sqlc.arg(enabled)::boolean THEN NOW() + INTERVAL '1 minute' ELSE NULL END
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = sqlc.arg(handler)::varchar(128) AND deleted_at IS NULL
);

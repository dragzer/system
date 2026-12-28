-- name: SyncScheduledJobSeedInsert
INSERT INTO sys_scheduled_job
  (name, handler, plugin_id, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT $1::varchar(128), $2::varchar(128), $3::varchar(16), $4::varchar(128),
  $5::jsonb, $6::int, $7::int, $8::boolean,
  CASE WHEN $8::boolean THEN NOW() + INTERVAL '1 minute' ELSE NULL END
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = $2::varchar(128) AND deleted_at IS NULL
)

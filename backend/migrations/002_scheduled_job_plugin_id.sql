BEGIN;

-- Scheduled jobs declared by a plugin carry its ID so the runner and admin API
-- can filter on "current binary has this plugin compiled and enabled" without
-- parsing the handler string. Core jobs keep the empty default.
ALTER TABLE sys_scheduled_job
  ADD COLUMN IF NOT EXISTS plugin_id VARCHAR(16) NOT NULL DEFAULT '';

UPDATE sys_scheduled_job
SET plugin_id = 'notice'
WHERE handler = 'notice.publish_due' AND plugin_id = '' AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_scheduled_job_plugin_id ON sys_scheduled_job (plugin_id);

COMMIT;

-- name: RunHandlerDeleteSysRefreshToken
DELETE FROM sys_refresh_token
      WHERE id IN (
        SELECT id FROM sys_refresh_token
        WHERE expires_at < %s
           OR (revoked_at IS NOT NULL AND revoked_at < %s)
        LIMIT 10000
      )

-- name: RunHandlerDeleteSysLoginLog
DELETE FROM sys_login_log WHERE id IN (
        SELECT id FROM sys_login_log WHERE created_at < %s LIMIT 10000)

-- name: RunHandlerDeleteSysOperationLog
DELETE FROM sys_operation_log WHERE id IN (
        SELECT id FROM sys_operation_log WHERE created_at < %s LIMIT 10000)

-- name: RunHandlerUpdateSysFile
UPDATE sys_file SET deleted_at = NOW(), status = 'purged'
      WHERE id IN (
        SELECT id FROM sys_file
        WHERE status = 'failed' AND deleted_at IS NULL
          AND created_at < %s
        LIMIT 10000
      )

-- name: RunHandlerDeleteSysScheduledJobLog
DELETE FROM sys_scheduled_job_log
      WHERE id IN (
        SELECT id FROM sys_scheduled_job_log
        WHERE started_at < %s
        LIMIT 10000
      )

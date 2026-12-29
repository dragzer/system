-- Outbound mail audit trail.
-- name: InsertMailLog :exec
INSERT INTO sys_mail_log
  (tenant_id, mail_config_id, mail_config_name, source, recipient, subject, content,
   status, error, sent_at, template_code, template_lang)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, sqlc.narg('sent_at'), $10, $11);

-- name: CountMailLogs :one
SELECT COUNT(*) FROM sys_mail_log
WHERE (sqlc.arg(pattern)::text = '' OR recipient ILIKE sqlc.arg(pattern)::text OR subject ILIKE sqlc.arg(pattern)::text OR content ILIKE sqlc.arg(pattern)::text)
  AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status)::text);

-- The name is snapshotted onto the log at send time, so history never depends
-- on the config row surviving. The LEFT JOIN is only a fallback for rows that
-- predate the snapshot column; it deliberately ignores deleted_at as well.
-- name: ListMailLogs :many
SELECT l.id, l.tenant_id, l.source, l.recipient, l.subject, l.content, l.status, l.error, l.created_at,
       l.mail_config_id, COALESCE(NULLIF(l.mail_config_name, ''), c.name, '') AS mail_config_name, l.sent_at,
       l.template_code, l.template_lang
FROM sys_mail_log l
LEFT JOIN sys_mail_config c ON c.id = l.mail_config_id
WHERE (sqlc.arg(pattern)::text = '' OR l.recipient ILIKE sqlc.arg(pattern)::text OR l.subject ILIKE sqlc.arg(pattern)::text OR l.content ILIKE sqlc.arg(pattern)::text)
  AND (sqlc.arg(status)::text = '' OR l.status = sqlc.arg(status)::text)
ORDER BY l.created_at DESC, l.id DESC
LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(row_offset);

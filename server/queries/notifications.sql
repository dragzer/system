-- name: CreateNotification :one
INSERT INTO sys_notification (user_id, channel, title, content, biz_type, biz_id)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, user_id, channel, title, content, biz_type, biz_id, read_at, created_at;

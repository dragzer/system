-- name: ListOAuth2Clients :many
SELECT id, client_id, secret, logo, description, status, user_type,
  authorized_grant_types, redirect_uris, scopes, auto_approve_scopes, authorities,
  access_token_validity_seconds, refresh_token_validity_seconds, builtin, created_at, updated_at
FROM sys_oauth2_client
WHERE deleted_at IS NULL
ORDER BY builtin DESC, id;

-- name: GetOAuth2ClientByID :one
SELECT id, client_id, secret, logo, description, status, user_type,
  authorized_grant_types, redirect_uris, scopes, auto_approve_scopes, authorities,
  access_token_validity_seconds, refresh_token_validity_seconds, builtin, created_at, updated_at
FROM sys_oauth2_client
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetOAuth2ClientByClientID :one
SELECT id, client_id, secret, logo, description, status, user_type,
  authorized_grant_types, redirect_uris, scopes, auto_approve_scopes, authorities,
  access_token_validity_seconds, refresh_token_validity_seconds, builtin, created_at, updated_at
FROM sys_oauth2_client
WHERE client_id = $1 AND deleted_at IS NULL;

-- name: CreateOAuth2Client :one
INSERT INTO sys_oauth2_client
  (client_id, secret, logo, description, status, user_type,
   authorized_grant_types, redirect_uris, scopes, auto_approve_scopes, authorities,
   access_token_validity_seconds, refresh_token_validity_seconds, builtin)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
RETURNING id;

-- name: UpdateOAuth2Client :execrows
UPDATE sys_oauth2_client SET
  secret = $2, logo = $3, description = $4, user_type = $5,
  authorized_grant_types = $6, redirect_uris = $7, scopes = $8,
  auto_approve_scopes = $9, authorities = $10,
  access_token_validity_seconds = $11, refresh_token_validity_seconds = $12,
  updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: UpdateOAuth2ClientStatus :execrows
UPDATE sys_oauth2_client SET status = $2, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: DeleteOAuth2Client :execrows
DELETE FROM sys_oauth2_client
WHERE id = $1 AND builtin = FALSE AND deleted_at IS NULL;

-- name: InsertOAuth2Code :exec
INSERT INTO sys_oauth2_code
  (code, client_id, user_id, user_type, redirect_uri, scopes, state, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ConsumeOAuth2Code :one
UPDATE sys_oauth2_code SET consumed_at = NOW()
WHERE code = $1 AND client_id = $2 AND redirect_uri = $3
  AND consumed_at IS NULL AND expires_at > NOW()
RETURNING user_id, user_type, scopes, state;

-- name: PruneExpiredOAuth2Codes :execrows
DELETE FROM sys_oauth2_code
WHERE expires_at < NOW() - INTERVAL '1 day';

-- name: InsertOAuth2RefreshToken :one
INSERT INTO sys_refresh_token
  (user_id, tenant_id, token_hash, family_id, client_id, scopes, login_method,
   device_id, device_name, ip, user_agent, expires_at, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $1)
RETURNING id;

-- name: FindOAuth2RefreshSession :one
SELECT rt.id, rt.user_id, rt.tenant_id, u.username, rt.token_hash, rt.family_id,
  rt.client_id, rt.scopes, rt.expires_at, rt.revoked_at
FROM sys_refresh_token rt
INNER JOIN sys_user u ON u.id = rt.user_id
WHERE rt.token_hash = $1 AND u.deleted_at IS NULL
LIMIT 1;

-- name: CountOAuth2ClientTokens :one
SELECT COUNT(*)
FROM sys_refresh_token
WHERE client_id = $1 AND revoked_at IS NULL AND expires_at > NOW();

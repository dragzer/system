-- Public persistence helpers for compiled-in plugins (internal/store/plugin_helpers.go).
-- Plugins own their own tables through their own sqlc package; these statements
-- cover the core tables a plugin may legitimately touch (social identities and
-- tenant briefs), always filtered by an explicit user_type so admin and member
-- rows can never leak into each other. A provider row marked 'both' serves
-- both surfaces; its bindings still carry the concrete surface in user_type.

-- name: SocialProviderAuthByID
SELECT id, provider_type, client_id, client_secret_encrypted, callback_url
FROM sys_social_provider
WHERE id = $1 AND (user_type = $2 OR user_type = 'both') AND enabled = TRUE AND deleted_at IS NULL

-- name: SocialIdentityUserByExternal
SELECT user_id FROM sys_social_user
WHERE provider_id = $1 AND external_user_id = $2 AND user_type = $3

-- name: SocialIdentityUserByUnion
SELECT i.user_id FROM sys_social_user i
JOIN sys_social_provider p ON p.id = i.provider_id
WHERE p.provider_type = $1 AND i.union_id = $2 AND i.union_id <> ''
  AND i.user_type = $3 AND (p.user_type = $3 OR p.user_type = 'both')
ORDER BY i.id LIMIT 1

-- name: SocialIdentityByID
SELECT id, user_id, provider_id, union_id, external_user_id, external_username, external_email
FROM sys_social_user WHERE id = $1 AND user_type = $2

-- name: SocialIdentitiesByUser
SELECT i.id, i.user_id, i.provider_id, COALESCE(p.provider_type, ''), COALESCE(p.provider_type, ''),
  i.external_user_id, i.external_username, i.external_email, i.union_id, i.avatar_url,
  i.bound_at, i.last_login_at
FROM sys_social_user i
LEFT JOIN sys_social_provider p ON p.id = i.provider_id
WHERE i.user_id = $1 AND i.user_type = $2
ORDER BY i.bound_at DESC, i.id DESC

-- name: SocialIdentitiesByUsers
SELECT i.id, i.user_id, i.provider_id, COALESCE(p.provider_type, ''), COALESCE(p.provider_type, ''),
  i.external_user_id, i.external_username, i.external_email, i.union_id, i.avatar_url,
  i.bound_at, i.last_login_at
FROM sys_social_user i
LEFT JOIN sys_social_provider p ON p.id = i.provider_id
WHERE i.user_type = $1 AND i.user_id = ANY($2::bigint[])
ORDER BY i.bound_at DESC, i.id DESC

-- name: SocialProviderTypesByUsers
SELECT DISTINCT i.user_id, p.provider_type
FROM sys_social_user i
JOIN sys_social_provider p ON p.id = i.provider_id
WHERE i.user_type = $1 AND i.user_id = ANY($2::bigint[])
  AND (p.user_type = $1 OR p.user_type = 'both') AND p.deleted_at IS NULL
ORDER BY i.user_id, p.provider_type

-- name: CreateSocialIdentity
INSERT INTO sys_social_user
  (user_type, user_id, provider_id, external_user_id, external_username, external_email,
   union_id, avatar_url, profile_json, last_login_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW())

-- name: CountSocialIdentities
SELECT COUNT(*) FROM sys_social_user WHERE user_id = $1 AND user_type = $2

-- name: DeleteSocialIdentity
DELETE FROM sys_social_user WHERE id = $1 AND user_type = $2

-- name: DeleteSocialIdentitiesByUser
DELETE FROM sys_social_user WHERE user_id = $1 AND user_type = $2

-- name: SocialBoundUserIDs
SELECT DISTINCT user_id FROM sys_social_user WHERE user_type = $1 ORDER BY user_id

-- name: SocialProviderUserIDs
SELECT DISTINCT i.user_id FROM sys_social_user i
JOIN sys_social_provider p ON p.id = i.provider_id
WHERE i.user_type = $1 AND p.provider_type = $2
ORDER BY i.user_id

-- name: TenantBriefsByIDs
SELECT id, code, name, enabled, (deleted_at IS NULL) AS live
FROM sys_tenant WHERE id = ANY($1::bigint[])

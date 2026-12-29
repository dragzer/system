-- Mail template catalogue and per-language overrides (platform-global, no RLS).
-- name: ListMailTemplates :many
SELECT id, code, category, enabled, created_at, updated_at, updated_by
FROM sys_mail_template
ORDER BY id ASC;

-- name: GetMailTemplateByCode :one
SELECT id, code, category, enabled, created_at, updated_at, updated_by
FROM sys_mail_template
WHERE code = $1;

-- name: ListMailTemplateContentsByCode :many
SELECT c.lang, c.subject, c.content, c.text_content, c.updated_at, c.updated_by
FROM sys_mail_template_content c
JOIN sys_mail_template t ON t.id = c.template_id
WHERE t.code = $1
ORDER BY c.lang ASC;

-- name: ListAllMailTemplateContents :many
SELECT t.code, c.lang, c.subject, c.content, c.text_content, c.updated_at, c.updated_by
FROM sys_mail_template_content c
JOIN sys_mail_template t ON t.id = c.template_id
ORDER BY t.id ASC, c.lang ASC;

-- name: UpsertMailTemplateContent :execrows
INSERT INTO sys_mail_template_content
  (template_id, lang, subject, content, text_content, updated_at, updated_by)
SELECT id, $2, $3, $4, $5, NOW(), $6
FROM sys_mail_template
WHERE code = $1
ON CONFLICT (template_id, lang) DO UPDATE
SET subject = EXCLUDED.subject,
    content = EXCLUDED.content,
    text_content = EXCLUDED.text_content,
    updated_at = NOW(),
    updated_by = EXCLUDED.updated_by;

-- name: TouchMailTemplate :execrows
UPDATE sys_mail_template
SET updated_at = NOW(), updated_by = $2
WHERE code = $1;

-- name: SetMailTemplateEnabled :execrows
UPDATE sys_mail_template
SET enabled = $2, updated_at = NOW(), updated_by = $3
WHERE code = $1;

-- name: DeleteMailTemplateContents :execrows
DELETE FROM sys_mail_template_content
WHERE template_id = (SELECT id FROM sys_mail_template WHERE code = $1);

-- name: DeleteMailTemplateContentByLang :execrows
DELETE FROM sys_mail_template_content
WHERE template_id = (SELECT id FROM sys_mail_template WHERE code = $1) AND lang = $2;

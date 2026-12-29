BEGIN;

-- Auth providers are contributed by installable plugins. The owning plugin is
-- stamped by the core from the compiled provider registry on write; user_type
-- is corrected from the provider type so a member-only provider can never be
-- stored for sys_user.
ALTER TABLE sys_social_provider
  ADD COLUMN IF NOT EXISTS plugin_id VARCHAR(32) NOT NULL DEFAULT '';

-- All provider types are owned by the dragzer/social plugin; user_type is
-- corrected from the provider type so a member-only provider can never be
-- stored for sys_user.
UPDATE sys_social_provider
SET plugin_id = 'social',
    user_type = CASE
      WHEN provider_type IN ('wechat_mini', 'wechat_mp', 'douyin') THEN 'member'
      ELSE 'admin'
    END;

CREATE INDEX IF NOT EXISTS idx_social_provider_plugin_id ON sys_social_provider (plugin_id);

-- One row per provider type overall, including disabled rows: a social login
-- capability is configured once, not once per state.
CREATE UNIQUE INDEX IF NOT EXISTS uk_social_provider_one_row
  ON sys_social_provider (provider_type) WHERE deleted_at IS NULL;

COMMIT;

-- 登录配置应用名称下线：sys_oauth2_client.name 只是给人看的别名，
-- 没有任何签发/授权路径消费它，clientId 已能唯一定位客户端。
-- Idempotent: DROP COLUMN IF EXISTS lets a re-run after a partial apply no-op.

BEGIN;

ALTER TABLE public.sys_oauth2_client DROP COLUMN IF EXISTS name;

COMMIT;

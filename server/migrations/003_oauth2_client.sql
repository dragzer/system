-- OAuth2 authorization service: client registry, one-time authorization codes,
-- and the client/scopes ledger columns on sys_refresh_token.
--
-- sys_oauth2_client describes this system as an authorization server (clients
-- to which we issue tokens), distinct from sys_social_provider where this
-- system acts as a client against external identity vendors.
-- The built-in default client carries the site-wide token lifetimes; YAML
-- AccessExpire / RefreshExpire stay as the first-seed values and fallback.
-- Idempotent: a crash between execution and the ledger write re-runs the file.

BEGIN;

CREATE TABLE IF NOT EXISTS public.sys_oauth2_client (
  id                             bigserial PRIMARY KEY,
  client_id                      varchar(64) NOT NULL UNIQUE,
  secret                         text NOT NULL DEFAULT '',
  name                           varchar(128) NOT NULL,
  logo                           varchar(512) NOT NULL DEFAULT '',
  description                    varchar(512) NOT NULL DEFAULT '',
  status                         boolean NOT NULL DEFAULT true,
  user_type                      varchar(16) NOT NULL DEFAULT 'both'
                                 CHECK (user_type IN ('admin', 'member', 'both')),
  authorized_grant_types         text NOT NULL,
  redirect_uris                  text NOT NULL DEFAULT '',
  scopes                         text NOT NULL DEFAULT 'user_info',
  auto_approve_scopes            text NOT NULL DEFAULT '',
  authorities                    text NOT NULL DEFAULT '',
  access_token_validity_seconds  integer NOT NULL DEFAULT 900,
  refresh_token_validity_seconds integer NOT NULL DEFAULT 604800,
  additional_information         jsonb NOT NULL DEFAULT '{}'::jsonb,
  builtin                        boolean NOT NULL DEFAULT false,
  created_at                     timestamptz NOT NULL DEFAULT now(),
  updated_at                     timestamptz NOT NULL DEFAULT now(),
  deleted_at                     timestamptz,
  CONSTRAINT sys_oauth2_client_validity_check
    CHECK (access_token_validity_seconds BETWEEN 60 AND 86400
       AND refresh_token_validity_seconds BETWEEN 300 AND 7776000)
);

CREATE INDEX IF NOT EXISTS idx_oauth2_client_user_type
  ON public.sys_oauth2_client (user_type, status, id) WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.sys_oauth2_code (
  code           varchar(128) PRIMARY KEY,
  client_id      varchar(64) NOT NULL REFERENCES public.sys_oauth2_client(client_id),
  user_id        bigint NOT NULL,
  user_type      varchar(16) NOT NULL,
  redirect_uri   text NOT NULL,
  scopes         text NOT NULL,
  state          varchar(256) NOT NULL DEFAULT '',
  expires_at     timestamptz NOT NULL,
  consumed_at    timestamptz,
  created_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_oauth2_code_user
  ON public.sys_oauth2_code (user_id, expires_at);

ALTER TABLE public.sys_refresh_token
  ADD COLUMN IF NOT EXISTS client_id varchar(64) NOT NULL DEFAULT 'default',
  ADD COLUMN IF NOT EXISTS scopes    text NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_refresh_token_client
  ON public.sys_refresh_token (client_id);

-- Empty secret marks the built-in client as internal-only: it drives
-- /api/auth/login lifetimes and cannot be used by an external confidential
-- client to exchange an authorization code.
INSERT INTO public.sys_oauth2_client
  (client_id, secret, name, status, user_type, authorized_grant_types,
   redirect_uris, scopes, auto_approve_scopes, authorities,
   access_token_validity_seconds, refresh_token_validity_seconds, builtin)
VALUES
  ('default', '', '知序管理后台', true, 'both', 'authorization_code,refresh_token',
   '', 'user_info', '', '', 900, 604800, true)
ON CONFLICT (client_id) DO NOTHING;

COMMIT;

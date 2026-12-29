-- Social providers may serve both account surfaces at once.
--
-- sys_social_provider.user_type gains 'both' for vendors that legitimately
-- sign in administrators and members (Apple, Google, GitHub, GitLab, WeChat).
-- Bindings in sys_social_user keep the concrete surface they were created on,
-- so the provider/user consistency trigger accepts a provider marked 'both'.
-- Idempotent: a crash between execution and the ledger write re-runs the file.

BEGIN;

ALTER TABLE public.sys_social_provider
  DROP CONSTRAINT IF EXISTS sys_social_provider_user_type_check;

ALTER TABLE public.sys_social_provider
  ADD CONSTRAINT sys_social_provider_user_type_check
  CHECK (user_type IN ('admin', 'member', 'both'));

CREATE OR REPLACE FUNCTION public.sys_social_user_check_provider_type() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.sys_social_provider p
                 WHERE p.id = NEW.provider_id
                   AND (p.user_type = NEW.user_type OR p.user_type = 'both')) THEN
    RAISE EXCEPTION 'social_user user_type % does not match provider %', NEW.user_type, NEW.provider_id;
  END IF;
  RETURN NEW;
END;
$$;

COMMIT;

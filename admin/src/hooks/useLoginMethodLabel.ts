import { useCallback, useMemo } from "react";
import { useTranslation } from "react-i18next";
import {
  providerLabelKey,
  useAuthProviderCatalog,
} from "@/hooks/useAuthProviderCatalog";
import { PROVIDER_TYPES, PROVIDER_TYPE_LABEL_KEYS } from "@/utils/provider-label";

// sys_login_log.login_method and sys_refresh_token.login_method share the same
// encoding: "password" for password sign-in and "oauth:<provider_type>" for
// social sign-in (oauth.go / oauth_bind.go).
export const PASSWORD_METHOD = "password";
export const OAUTH_METHOD_PREFIX = "oauth:";

/** Shared label formatter for login logs and the online-users token drawer. */
export function formatLoginMethod(
  raw: unknown,
  catalog: ReturnType<typeof useAuthProviderCatalog>,
  t: (key: string) => string,
) {
  const method = String(raw ?? "").trim();
  if (!method) return "—";
  if (method === PASSWORD_METHOD) {
    return t("system.security.loginMethodPassword");
  }
  if (method.startsWith(OAUTH_METHOD_PREFIX)) {
    const type = method.slice(OAUTH_METHOD_PREFIX.length);
    return providerLabelKey(catalog, type, t) || method;
  }
  return method;
}

export function loginMethodOptions(
  catalog: ReturnType<typeof useAuthProviderCatalog>,
  t: (key: string) => string,
) {
  return [
    { label: t("system.security.loginMethodPassword"), value: PASSWORD_METHOD },
    ...(catalog.length > 0
      ? catalog.map((item) => ({
          // Empty labelKey falls back to the static type key; translate the
          // resolved key so the fallback never renders a raw i18n key.
          label: t(
            item.labelKey
              || PROVIDER_TYPE_LABEL_KEYS[item.providerType]
              || item.providerType,
          ),
          value: `${OAUTH_METHOD_PREFIX}${item.providerType}`,
        }))
      : PROVIDER_TYPES.map((type) => ({
          label: t(PROVIDER_TYPE_LABEL_KEYS[type]),
          value: `${OAUTH_METHOD_PREFIX}${type}`,
        }))),
  ];
}

export function useLoginMethodLabel() {
  const { t } = useTranslation();
  const catalog = useAuthProviderCatalog();
  return useCallback(
    (raw: unknown) => formatLoginMethod(raw, catalog, t),
    [catalog, t],
  );
}

export function useLoginMethodOptions() {
  const { t } = useTranslation();
  const catalog = useAuthProviderCatalog();
  return useMemo(
    () => loginMethodOptions(catalog, t),
    [catalog, t],
  );
}

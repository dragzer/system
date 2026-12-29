import { useEffect, useState } from "react";
import {
  authProviderCatalogApi,
  type AuthProviderCatalogItem,
} from "@/api/system";
import { PROVIDER_TYPE_LABEL_KEYS } from "@/utils/provider-label";

/**
 * Enabled social login providers from the plugin-driven catalog. Optional
 * reads stay silent because non-platform admins may lack the catalog
 * permission; callers then fall back to the historical provider list.
 */
export function useAuthProviderCatalog() {
  const [catalog, setCatalog] = useState<AuthProviderCatalogItem[]>([]);
  useEffect(() => {
    let active = true;
    Promise.resolve()
      .then(() => authProviderCatalogApi(true))
      .then((items) => {
        if (active) setCatalog(items);
      })
      .catch(() => {
        /* permission or transport failure keeps the historical fallback */
      });
    return () => {
      active = false;
    };
  }, []);
  return catalog;
}

/** Catalog labelKey first, then the static fallback map, then the raw type. */
export function providerLabelKey(
  catalog: AuthProviderCatalogItem[],
  providerType: string,
  t: (key: string) => string,
) {
  const key =
    catalog.find((item) => item.providerType === providerType)?.labelKey ??
    PROVIDER_TYPE_LABEL_KEYS[providerType];
  return key ? t(key) : providerType;
}

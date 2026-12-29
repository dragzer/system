import type { AuthProviderCatalogItem } from "@/api/system";
import type { SearchFilterConfig } from "@/components/ResourceCrudPage";
import { PROVIDER_TYPES, PROVIDER_TYPE_LABEL_KEYS } from "@/utils/provider-label";

/**
 * Social-binding + date-range search filters shared by the account consoles
 * (平台用户 / 平台会员). Only the date label and its query keys differ.
 * With a catalog available, only providers contributed by enabled login
 * plugins are offered; otherwise the historical full list is the fallback.
 */
export function accountSearchFilters(
  t: (key: string) => string,
  date: { label: string; rangeKeys: [string, string] },
  catalog: AuthProviderCatalogItem[] = [],
): SearchFilterConfig[] {
  const providerOptions =
    catalog.length > 0
      ? catalog.map((item) => ({
          label: item.labelKey
            ? t(item.labelKey)
            : PROVIDER_TYPE_LABEL_KEYS[item.providerType] ?? item.providerType,
          value: item.providerType,
        }))
      : PROVIDER_TYPES.map((value) => ({
          label: PROVIDER_TYPE_LABEL_KEYS[value]
            ? t(PROVIDER_TYPE_LABEL_KEYS[value])
            : value,
          value,
        }));
  return [
    {
      key: "socialBound",
      label: t("system.users.socialBindingStatus"),
      options: [
        { label: t("system.users.socialBoundYes"), value: "true" },
        { label: t("system.users.socialBoundNo"), value: "false" },
      ],
      width: 140,
    },
    {
      key: "socialProvider",
      label: t("system.users.socialProvider"),
      options: providerOptions,
      width: 150,
    },
    {
      key: "dateRange",
      label: date.label,
      options: [],
      type: "dateRange",
      rangeKeys: date.rangeKeys,
      inputReadOnly: true,
      // Fits `YYYY-MM-DD 至 YYYY-MM-DD` without ellipsis; keep compact.
      width: 244,
    },
  ];
}

import { Tag, Tooltip } from "antd";
import { useTranslation } from "react-i18next";
import { EMPTY_CELL } from "@/utils/display";

const SURFACES = [
  {
    value: "admin",
    shortKey: "system.settings.authProvider.userTypeAdminShort",
    fullKey: "system.settings.authProvider.userTypeAdmin",
  },
  {
    value: "member",
    shortKey: "system.settings.authProvider.userTypeMemberShort",
    fullKey: "system.settings.authProvider.userTypeMember",
  },
] as const;

/** Expand the stored userType (admin / member / both) into account surfaces. */
export function accountSurfaces(value: unknown): string[] {
  if (value === "both") return ["admin", "member"];
  if (value === "admin" || value === "member") return [value];
  return [];
}

/**
 * List-cell display for `userType` shared by Login Config and Social Config:
 * one Tag per account surface with the short name (no 平台 / Platform prefix)
 * and a cell-level AntD Tooltip (matching 角色管理 → 备注 / TableEllipsisTip)
 * showing the full names on hover instead of a native `title` attribute.
 */
export function AccountSurfaceTags({ value }: { value: unknown }) {
  const { t } = useTranslation();
  const surfaces = accountSurfaces(value);
  const shown = SURFACES.filter((surface) => surfaces.includes(surface.value));
  if (!shown.length) return <>{EMPTY_CELL}</>;

  const fullNames = shown
    .map((surface) => t(surface.fullKey))
    .join(t("common.enumerationSeparator"));

  return (
    <Tooltip placement="top" title={fullNames}>
      <span className="list-tag-cell">
        {shown.map((surface) => (
          <Tag key={surface.value}>{t(surface.shortKey)}</Tag>
        ))}
      </span>
    </Tooltip>
  );
}

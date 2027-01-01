import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { App as AntApp, Tag, Tooltip } from "antd";
import { iconNode } from "@/router/menu-utils";
import { hasAccessByCodes } from "@/stores/access";
import { AccountSurfaceTags } from "@/components/AccountSurfaceTags";
import { ResourceCrudPage, type FieldConfig } from "@/components/ResourceCrudPage";

/** 登录配置 (配置管理 → 登录配置): OAuth2 applications issued by this system as
 * an authorization server. The built-in `default` client controls site-wide login
 * token lifetimes. Password/captcha policy lives in 网站配置, and live tokens are
 * managed under 在线用户 → 令牌列表.
 */
const CLIENT_CODE = {
  create: "system:config:login:oauth2-client:create",
  update: "system:config:login:oauth2-client:update",
  status: "system:config:login:oauth2-client:status",
  delete: "system:config:login:oauth2-client:delete",
} as const;

const SURFACE_MENU_ICONS = {
  admin: "lucide:users",
  member: "lucide:contact",
} as const;

/** OAuth2 grant_type enum values stay canonical in storage and API payloads;
 * the localized name is shown in the form with the code alongside it for
 * integration mapping, and on its own in the list. */
const GRANT_TYPES = [
  {
    value: "authorization_code",
    labelKey: "system.settings.config.login.client.grant.authorizationCode",
  },
  {
    value: "refresh_token",
    labelKey: "system.settings.config.login.client.grant.refreshToken",
  },
  {
    value: "client_credentials",
    labelKey: "system.settings.config.login.client.grant.clientCredentials",
  },
] as const;

export function grantTypeName(
  value: string,
  translate: (key: string) => string,
): string {
  const entry = GRANT_TYPES.find((item) => item.value === value);
  return entry ? translate(entry.labelKey) : value;
}

export function grantTypeLabel(
  value: string,
  translate: (key: string) => string,
): string {
  const entry = GRANT_TYPES.find((item) => item.value === value);
  return entry ? `${translate(entry.labelKey)} (${value})` : value;
}

/** Highlight the term in the authorities hint with its matching rule on hover. */
function authoritiesExtraNode(t: (key: string) => string): ReactNode {
  const keyPrefix = "system.settings.config.login.client";
  const extra = t(`${keyPrefix}.authoritiesExtra`);
  const term = t(`${keyPrefix}.authoritiesExtraTerm`);
  const rule = t(`${keyPrefix}.authoritiesRule`);
  const index = term ? extra.indexOf(term) : -1;
  if (index < 0) return extra;
  return (
    <>
      {extra.slice(0, index)}
      <Tooltip title={rule}>
        <span className="config-form-extra-tip">{term}</span>
      </Tooltip>
      {extra.slice(index + term.length)}
    </>
  );
}

export function csvList(value: unknown): string[] {
  if (Array.isArray(value)) {
    return value.map((item) => String(item).trim()).filter(Boolean);
  }
  return String(value ?? "")
    .split(",")
    .map((item) => item.trim())
    .filter(Boolean);
}

export function isValidRedirectUri(value: string): boolean {
  const text = value.trim();
  if (!text || /[*?#]/.test(text)) return false;
  try {
    const parsed = new URL(text);
    return (parsed.protocol === "http:" || parsed.protocol === "https:") &&
      Boolean(parsed.hostname);
  } catch {
    return false;
  }
}

export function surfacesForUserType(value: unknown): string[] {
  if (value === "both") return ["admin", "member"];
  if (value === "admin" || value === "member") return [value];
  return [];
}

export function storedUserType(surfaces: unknown): string {
  const list = csvList(surfaces);
  if (list.includes("admin") && list.includes("member")) return "both";
  if (list.includes("admin")) return "admin";
  if (list.includes("member")) return "member";
  return "both";
}

/** 把秒数换算成 年/月/日/时/分/秒 的可读时长，为 0 的单位省略。 */
export function formatSecondsDuration(
  totalSeconds: number,
  units: { year: string; month: string; day: string; hour: string; minute: string; second: string },
): string {
  const ladder: Array<[number, string]> = [
    [31536000, units.year],
    [2592000, units.month],
    [86400, units.day],
    [3600, units.hour],
    [60, units.minute],
    [1, units.second],
  ];
  let rest = Math.floor(totalSeconds);
  if (!Number.isFinite(rest) || rest <= 0) return "";
  const parts: string[] = [];
  for (const [size, label] of ladder) {
    const count = Math.floor(rest / size);
    if (count > 0) {
      parts.push(`${count}${label}`);
      rest -= count * size;
    }
  }
  return parts.join(" ");
}

/** 内置 default 客户端供本系统内部登录使用，按设计无密钥；其他客户端只要启用
 * authorization_code 或 client_credentials 就必须配置密钥。 */
function requiresClientSecret(builtin: unknown, grants: unknown): boolean {
  return !builtin && csvList(grants).some((grant) => grant !== "refresh_token");
}

export function LoginConfigPage({ headerTabs }: { headerTabs?: ReactNode } = {}) {
  const { t } = useTranslation();
  const { message } = AntApp.useApp();

  const durationUnits = {
    year: t("common.durationYear"),
    month: t("common.durationMonth"),
    day: t("common.durationDay"),
    hour: t("common.durationHour"),
    minute: t("common.durationMinute"),
    second: t("common.durationSecond"),
  };
  const secondsDurationNote = (value: number) =>
    formatSecondsDuration(value, durationUnits);

  const fields: FieldConfig[] = [
    {
      key: "enabled",
      label: t("common.enabled"),
      type: "switch",
    },
    {
      key: "clientId",
      label: t("system.settings.config.login.client.clientId"),
      type: "input",
      required: true,
      disabledOnEdit: true,
      extra: t("system.settings.config.login.client.clientIdExtra"),
      rules: [{ pattern: /^[a-zA-Z0-9_-]{2,64}$/, message: t("system.settings.config.login.client.clientIdExtra") }],
    },
    {
      key: "secret",
      label: t("system.settings.config.login.client.secret"),
      type: "password",
      dependencies: ["authorizedGrantTypes"],
      requiredWhen: ({ editing, getFieldValue }) =>
        requiresClientSecret(editing?.builtin, getFieldValue("authorizedGrantTypes")),
      rules: ({ editing, getFieldValue }) =>
        requiresClientSecret(editing?.builtin, getFieldValue("authorizedGrantTypes"))
          ? [{ required: true, whitespace: true, message: t("system.settings.config.login.client.secretRequired") }]
          : [],
    },
    {
      key: "logo",
      label: t("system.settings.config.login.client.logo"),
      type: "image",
      hideUploadText: true,
    },
    {
      key: "userType",
      label: t("system.settings.config.login.client.userType"),
      type: "cards",
      mode: "multiple",
      required: true,
      options: [
        {
          iconNode: iconNode(SURFACE_MENU_ICONS.admin),
          label: t("system.settings.authProvider.userTypeAdmin"),
          value: "admin",
        },
        {
          iconNode: iconNode(SURFACE_MENU_ICONS.member),
          label: t("system.settings.authProvider.userTypeMember"),
          value: "member",
        },
      ],
    },
    {
      key: "authorizedGrantTypes",
      label: t("system.settings.config.login.client.grantTypes"),
      type: "select",
      mode: "multiple",
      required: true,
      options: GRANT_TYPES.map(({ value }) => ({
        label: grantTypeLabel(value, t),
        value,
      })),
    },
    {
      key: "redirectUris",
      label: t("system.settings.config.login.client.redirectUris"),
      type: "select",
      mode: "tags",
      extra: t("system.settings.config.login.client.redirectUrisExtra"),
      onChange: (value, helpers) => {
        const next = csvList(value);
        const valid = next.filter(isValidRedirectUri);
        if (valid.length !== next.length) {
          void message.error(t("system.settings.config.login.client.redirectUriInvalid"));
          helpers.setFieldValue("redirectUris", valid);
        }
      },
      rules: [
        {
          validator: (_rule, value) => {
            const invalid = csvList(value).filter((item) => !isValidRedirectUri(item));
            return invalid.length
              ? Promise.reject(new Error(t("system.settings.config.login.client.redirectUriInvalid")))
              : Promise.resolve();
          },
        },
      ],
    },
    {
      key: "scopes",
      label: t("system.settings.config.login.client.scopes"),
      type: "select",
      mode: "tags",
      extra: t("system.settings.config.login.client.scopesExtra"),
      onChange: (value, helpers) => {
        const scopes = [...new Set(csvList(value))];
        const approved = csvList(helpers.getFieldValue("autoApproveScopes"))
          .filter((scope) => scopes.includes(scope));
        helpers.setFieldValue("scopes", scopes);
        helpers.setFieldValue("autoApproveScopes", approved);
      },
    },
    {
      key: "autoApproveScopes",
      label: t("system.settings.config.login.client.autoApproveScopes"),
      type: "select",
      mode: "multiple",
      optionDependencies: ["scopes"],
      optionLoader: async ({ values }) =>
        csvList(values.scopes).map((scope) => ({ label: scope, value: scope })),
    },
    {
      key: "authorities",
      label: t("system.settings.config.login.client.authorities"),
      type: "select",
      mode: "tags",
      extra: authoritiesExtraNode(t),
      dependencies: ["authorizedGrantTypes"],
      visibleWhen: (getFieldValue) =>
        csvList(getFieldValue("authorizedGrantTypes")).includes("client_credentials"),
    },
    {
      key: "accessTokenValiditySeconds",
      label: t("system.settings.config.login.client.accessTtl"),
      type: "number",
      required: true,
      numeric: true,
      numberInput: true,
      unit: t("system.settings.config.login.client.secondsUnit"),
      numberNote: secondsDurationNote,
    },
    {
      key: "refreshTokenValiditySeconds",
      label: t("system.settings.config.login.client.refreshTtl"),
      type: "number",
      required: true,
      numeric: true,
      numberInput: true,
      unit: t("system.settings.config.login.client.secondsUnit"),
      numberNote: secondsDurationNote,
    },
    {
      key: "description",
      label: t("system.settings.config.login.client.description"),
      type: "textarea",
    },
  ];

  return (
    <ResourceCrudPage
      headerTabs={headerTabs}
      endpoint="/system/oauth2-clients"
      title={t("system.settings.config.login.client.title")}
      createCode={CLIENT_CODE.create}
      updateCode={CLIENT_CODE.update}
      deleteCode={CLIENT_CODE.delete}
      paged={false}
      searchMode="none"
      defaultValues={{
        enabled: true,
        userType: ["admin", "member"],
        authorizedGrantTypes: [],
        redirectUris: [],
        scopes: [],
        autoApproveScopes: [],
        authorities: [],
        accessTokenValiditySeconds: 900,
        refreshTokenValiditySeconds: 604800,
      }}
      fields={fields}
      mapRecordValues={(values) => ({
        ...values,
        enabled: values.status,
        userType: surfacesForUserType(values.userType),
        authorizedGrantTypes: csvList(values.authorizedGrantTypes),
        redirectUris: csvList(values.redirectUris),
        scopes: csvList(values.scopes),
        autoApproveScopes: csvList(values.autoApproveScopes),
        authorities: csvList(values.authorities),
      })}
      mapSubmitValues={(values, editing) => ({
        ...values,
        logo: csvList(values.logo).join(","),
        // Status is toggled from the list switch, not in the drawer: preserve
        // the existing status on edit instead of reviving the create default.
        status: editing ? Boolean(editing.status) : values.enabled !== false,
        userType: storedUserType(values.userType),
        authorizedGrantTypes: csvList(values.authorizedGrantTypes).join(","),
        redirectUris: csvList(values.redirectUris).join(","),
        scopes: csvList(values.scopes).join(","),
        autoApproveScopes: csvList(values.autoApproveScopes).join(","),
        authorities: csvList(values.authorities).join(","),
      })}
      statusSwitchDisabled={(record) =>
        Boolean(record.builtin) || !hasAccessByCodes([CLIENT_CODE.status])
      }
      deleteDisabled={(record) => Boolean(record.builtin)}
      deleteDisabledReason={() => t("system.settings.config.login.client.builtinProtected")}
      columns={[
        { dataIndex: "clientId", title: t("system.settings.config.login.client.clientId"), width: 160 },
        {
          dataIndex: "userType",
          title: t("system.settings.config.login.client.userType"),
          width: 150,
          render: (value) => <AccountSurfaceTags value={value} />,
        },
        {
          dataIndex: "authorizedGrantTypes",
          title: t("system.settings.config.login.client.grantTypes"),
          width: 240,
          wrap: true,
          render: (value) => {
            const grants = csvList(value);
            return grants.length
              ? grants.map((grant) => grantTypeName(grant, t))
                  .join(t("common.enumerationSeparator"))
              : "—";
          },
        },
        {
          dataIndex: "accessTokenValiditySeconds",
          title: t("system.settings.config.login.client.accessTtl"),
          width: 180,
          render: (value) => secondsDurationNote(Number(value)),
        },
        {
          dataIndex: "refreshTokenValiditySeconds",
          title: t("system.settings.config.login.client.refreshTtl"),
          width: 180,
          render: (value) => secondsDurationNote(Number(value)),
        },
        {
          dataIndex: "builtin",
          title: t("system.settings.config.login.client.builtin"),
          width: 90,
          render: (value) =>
            value ? (
              <Tag color="blue">{t("system.settings.config.login.client.builtinYes")}</Tag>
            ) : (
              <Tag>{t("system.settings.config.login.client.builtinNo")}</Tag>
            ),
        },
        { dataIndex: "enabled", title: t("common.status") },
      ]}
    />
  );
}

import { useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import type { ReactNode } from "react";
import { Modal, Typography } from "antd";
import { CheckCircleFilled, ClockCircleOutlined, CloseCircleFilled, LoadingOutlined } from "@ant-design/icons";
import { PlugZap } from "lucide-react";
import { iconNode } from "@/router/menu-utils";
import {
  type AuthProviderCatalogItem,
  type AuthProviderTestCheck,
  authProviderCatalogApi,
  listResourceApi,
  testAuthProviderApi,
} from "@/api/system";
import { ResourceCrudPage, type FieldConfig } from "@/components/ResourceCrudPage";
import { TableEllipsisTip } from "@/components/TableEllipsisTip";
import type { PagedResult } from "@/types";

/**
 * Social config providers (系统设置 → 社交配置).
 *
 * Available vendors, their account surfaces, endpoint defaults and extra
 * fields come from the backend catalog, which is filtered by the enabled login
 * plugins. The provider picker comes first; the account-surface option cards
 * then derive their 平台用户 / 平台会员 choices from the chosen vendor
 * and checks every surface that vendor supports. On submit the checked
 * surfaces collapse back into the stored `userType` (admin / member / both),
 * which the backend persists after validating it against the vendor's catalog
 * capabilities.
 * There is no custom name field: labels always resolve from the catalog/i18n.
 * client_secret is stored encrypted and echoed back on edit.
 */

type FieldChangeHelpers = {
  setFieldValue: (name: string, value: unknown) => void;
};

type UserType = AuthProviderCatalogItem["userType"];
type Surface = "admin" | "member";

const SURFACE_LABEL_KEYS: Record<Surface, string> = {
  admin: "system.settings.authProvider.userTypeAdmin",
  member: "system.settings.authProvider.userTypeMember",
};

/** Same menu icon names as 平台用户 (`system_user`) and 平台会员 (`member_account`). */
const SURFACE_MENU_ICONS: Record<Surface, string> = {
  admin: "lucide:users",
  member: "lucide:contact",
};

/** Expand the stored surface (admin / member / both) into selectable cards. */
function surfacesFor(userType: unknown): Surface[] {
  if (userType === "both") return ["admin", "member"];
  if (userType === "admin" || userType === "member") return [userType];
  return [];
}

/** Collapse the checked cards back into the stored surface value. */
function storedUserTypeFor(surfaces: unknown): UserType | undefined {
  const selected = Array.isArray(surfaces) ? surfaces : [];
  const admin = selected.includes("admin");
  const member = selected.includes("member");
  if (admin && member) return "both";
  if (admin) return "admin";
  if (member) return "member";
  return undefined;
}

const PROVIDER_CHECK_KEYS = ["credentials", "endpoints", "reachability"] as const;

export const AuthProviderPage = ({ headerTabs }: { headerTabs?: ReactNode } = {}) => {
  const { t } = useTranslation();
  const [modal, contextHolder] = Modal.useModal();
  const [catalog, setCatalog] = useState<AuthProviderCatalogItem[]>([]);
  const [configuredTypes, setConfiguredTypes] = useState<string[]>([]);
  const [loaded, setLoaded] = useState(false);

  const refresh = useCallback(async () => {
    const [items, rows] = await Promise.all([
      authProviderCatalogApi(),
      listResourceApi<PagedResult<Record<string, unknown> & { id: number }>>(
        "/system/auth-providers",
        { pageSize: 1000 },
      ),
    ]);
    setCatalog(items);
    setConfiguredTypes(
      (rows.items ?? [])
        .map((row) => String(row.providerType ?? ""))
        .filter(Boolean),
    );
  }, []);

  useEffect(() => {
    let active = true;
    refresh()
      .catch(() => {
        // Request layer toasts transport/permission failures; keep the page empty.
      })
      .finally(() => {
        if (active) setLoaded(true);
      });
    return () => {
      active = false;
    };
  }, [refresh]);

  const catalogByType = useMemo(
    () => new Map(catalog.map((item) => [item.providerType, item])),
    [catalog],
  );
  const defaultProvider = catalog[0];
  const allConfigured =
    catalog.length === 0 ||
    (catalog.length > 0 && catalog.every((item) => configuredTypes.includes(item.providerType)));
  const defaultValues = useMemo(() => {
    const base: Record<string, unknown> = { sort: 0, enabled: true };
    if (defaultProvider) {
      base.providerType = defaultProvider.providerType;
      base.userType = surfacesFor(defaultProvider.userType);
      base.authorizationUrl = defaultProvider.defaults?.authorizeUrl ?? "";
      base.tokenUrl = defaultProvider.defaults?.tokenUrl ?? "";
      base.userInfoUrl = defaultProvider.defaults?.userInfoUrl ?? "";
      base.scopes = defaultProvider.defaults?.scopes ?? "";
    } else {
      base.userType = [];
    }
    return base;
  }, [defaultProvider]);

  const runConnectionTest = async (id: number) => {
    // Paint every check up front. The active one spins while its probe runs,
    // then turns into a check or a cross; pending rows stay neutral.
    const checks: AuthProviderTestCheck[] = [];
    let activeKey: string | null = PROVIDER_CHECK_KEYS[0];
    const renderChecks = () => (
      <ul style={{ listStyle: "none", margin: "8px 0 0", paddingLeft: 0 }}>
        {PROVIDER_CHECK_KEYS.map((key) => {
          const check = checks.find((item) => item.key === key);
          const label = t(`system.settings.authProvider.check.${key}`, { defaultValue: key });
          const description = t(`system.settings.authProvider.check.${key}Desc`, { defaultValue: "" });
          const isActive = activeKey === key;
          return (
            <li
              key={key}
              style={{ alignItems: "flex-start", display: "flex", gap: 8, marginBottom: 10 }}
            >
              <span style={{ flex: "0 0 auto", fontSize: 16, lineHeight: "20px" }}>
                {check ? (
                  check.ok
                    ? <CheckCircleFilled style={{ color: "#52c41a" }} />
                    : <CloseCircleFilled style={{ color: "#ff4d4f" }} />
                ) : isActive ? (
                  <LoadingOutlined />
                ) : (
                  <ClockCircleOutlined style={{ color: "#bfbfbf" }} />
                )}
              </span>
              <span style={{ minWidth: 0 }}>
                <strong>{label}</strong>
                {description ? <div style={{ fontSize: 12, opacity: 0.75 }}>{description}</div> : null}
                {check?.detail ? (
                  <div style={{ fontSize: 12, opacity: 0.65 }}>{check.detail}</div>
                ) : isActive ? (
                  <div style={{ fontSize: 12, opacity: 0.65 }}>
                    {t("system.settings.authProvider.check.checking")}
                  </div>
                ) : null}
              </span>
            </li>
          );
        })}
      </ul>
    );
    const instance = modal.info({
      centered: true,
      icon: <LoadingOutlined />,
      title: t("system.settings.authProvider.testing"),
      content: renderChecks(),
      okButtonProps: { hidden: true },
      closable: false,
      maskClosable: false,
    });
    try {
      let allOK = true;
      for (const key of PROVIDER_CHECK_KEYS) {
        activeKey = key;
        instance.update({
          icon: <LoadingOutlined />,
          title: t("system.settings.authProvider.testing"),
          content: renderChecks(),
          okButtonProps: { hidden: true },
          closable: false,
          maskClosable: false,
        });
        const result = await testAuthProviderApi(id, key);
        const [rawCheck] = result.checks;
        if (!rawCheck) {
          activeKey = null;
          continue;
        }
        // The step we requested is authoritative: even an older backend that
        // ignores `check` and returns the first item every time still paints
        // three distinct, correctly labelled rows.
        const check = { ...rawCheck, key };
        const existing = checks.findIndex((item) => item.key === key);
        if (existing >= 0) checks[existing] = check;
        else checks.push(check);
        if (!check.ok) allOK = false;
        activeKey = null;
        instance.update({
          icon: <LoadingOutlined />,
          title: t("system.settings.authProvider.testing"),
          content: renderChecks(),
          okButtonProps: { hidden: true },
          closable: false,
          maskClosable: false,
        });
      }
      instance.update({
        icon: allOK
          ? <CheckCircleFilled style={{ color: "#52c41a" }} />
          : <CloseCircleFilled style={{ color: "#ff4d4f" }} />,
        title: allOK
          ? t("system.settings.authProvider.testSuccess")
          : t("system.settings.authProvider.testFailed"),
        content: renderChecks(),
        okButtonProps: { hidden: false },
        closable: true,
        maskClosable: true,
      });
    } catch {
      // The request layer already toasts transport/permission failures; keep
      // whatever checks finished visible and resolve out of the loading state.
      activeKey = null;
      instance.update({
        icon: <CloseCircleFilled style={{ color: "#ff4d4f" }} />,
        title: t("system.settings.authProvider.testFailed"),
        content: checks.length ? renderChecks() : null,
        okButtonProps: { hidden: false },
        closable: true,
        maskClosable: true,
      });
    }
  };

  const hasAgentId = (type: unknown) => {
    const resolved = typeof type === "string" ? type : defaultProvider?.providerType;
    return !!resolved && (catalogByType.get(resolved)?.fields ?? []).includes("agentId");
  };

  const loadUserTypeOptions = useCallback(
    (type: unknown) => {
      const resolved = typeof type === "string" ? type : defaultProvider?.providerType;
      const spec = resolved ? catalogByType.get(resolved) : undefined;
      return surfacesFor(spec?.userType).map((surface) => ({
        iconNode: iconNode(SURFACE_MENU_ICONS[surface]),
        label: t(SURFACE_LABEL_KEYS[surface]),
        value: surface,
      }));
    },
    [catalogByType, defaultProvider, t],
  );

  const fields: FieldConfig[] = useMemo(() => {
    const result: FieldConfig[] = [];
    if (catalog.length > 1) {
      result.push({
        key: "providerType",
        label: t("system.settings.authProvider.typeLabel"),
        required: true,
        selectAsDropdown: true,
        type: "select",
        disabledOnEdit: true,
        options: catalog.map((item) => ({
          label: t(item.labelKey, { defaultValue: item.providerType }),
          value: item.providerType,
        })),
        onChange: (value, helpers: FieldChangeHelpers) => {
          const spec = typeof value === "string" ? catalogByType.get(value) : undefined;
          const defaults = spec?.defaults;
          // The account surface is intrinsic to the vendor: default-check every
          // surface that vendor supports so the form never suggests a narrower
          // stored value than the catalog spec.
          helpers.setFieldValue("userType", surfacesFor(spec?.userType));
          helpers.setFieldValue("authorizationUrl", defaults?.authorizeUrl ?? "");
          helpers.setFieldValue("tokenUrl", defaults?.tokenUrl ?? "");
          helpers.setFieldValue("userInfoUrl", defaults?.userInfoUrl ?? "");
          helpers.setFieldValue("scopes", defaults?.scopes ?? "");
          helpers.setFieldValue("agentId", "");
        },
      });
    }
    if (catalog.length > 0) {
      result.push({
        key: "userType",
        label: t("system.settings.authProvider.userType"),
        type: "cards",
        mode: "multiple",
        required: true,
        disabledOnEdit: true,
        optionDependencies: ["providerType"],
        optionLoader: async ({ values }) => loadUserTypeOptions(values.providerType),
        // `required` already emits one "请输入适用账号" error for empty
        // selections (the built-in rule treats an empty array as missing), so a
        // duplicate custom validator here would render the message twice.
      });
    }
    result.push(
      {
        key: "clientId",
        label: t("system.settings.authProvider.clientId"),
        required: true,
      },
      {
        key: "clientSecret",
        label: t("system.settings.authProvider.clientSecret"),
        type: "password",
        required: true,
        rules: [
          {
            validator: (_rule, value) =>
              String(value ?? "").trim()
                ? Promise.resolve()
                : Promise.reject(
                    new Error(t("system.settings.authProvider.clientSecretRequired")),
                  ),
          },
        ],
      },
      {
        key: "agentId",
        label: t("system.settings.authProvider.agentId"),
        extra: t("system.settings.authProvider.agentIdHint"),
        dependencies: ["providerType"],
        visibleWhen: (getFieldValue) => hasAgentId(getFieldValue("providerType")),
        requiredWhen: (context) => hasAgentId(context.getFieldValue("providerType")),
        rules: ({ getFieldValue }) => [
          {
            validator: (_rule, value) => {
              if (hasAgentId(getFieldValue("providerType")) && !String(value ?? "").trim()) {
                return Promise.reject(new Error(t("system.settings.authProvider.agentIdRequired")));
              }
              return Promise.resolve();
            },
          },
        ],
      },
      {
        key: "authorizationUrl",
        label: t("system.settings.authProvider.authorizeUrl"),
      },
      {
        key: "tokenUrl",
        label: t("system.settings.authProvider.tokenUrl"),
      },
      {
        key: "userInfoUrl",
        label: t("system.settings.authProvider.userInfoUrl"),
      },
      { key: "scopes", label: t("system.security.scopesLabel") },
      {
        key: "sort",
        label: t("system.settings.authProvider.sort"),
        type: "number",
      },
      {
        key: "remark",
        label: t("system.settings.authProvider.remark"),
        type: "textarea",
      },
      {
        key: "enabled",
        label: t("common.enabled"),
        type: "switch",
      },
    );
    return result;
  }, [catalog, catalogByType, defaultProvider, loadUserTypeOptions, t]);

  if (!loaded) return null;

  return (
    <>
    {contextHolder}
    <ResourceCrudPage
      title={t("system.settings.authProvider.title")}
      endpoint="/system/auth-providers"
      headerTabs={headerTabs}
      searchMode="none"
      defaultValues={defaultValues}
      hideCreate={allConfigured}
      onChanged={() => {
        void refresh().catch(() => {});
      }}
      createCode="system:config:auth-provider:create"
      updateCode="system:config:auth-provider:update"
      deleteCode="system:config:auth-provider:delete"
      mapRecordValues={(values) => ({
        ...values,
        userType: surfacesFor(values.userType),
      })}
      mapSubmitValues={(values) => {
        const userType = storedUserTypeFor(values.userType);
        return userType ? { ...values, userType } : values;
      }}
      columns={[
        {
          title: t("system.settings.authProvider.typeLabel"),
          dataIndex: "providerType",
          width: 160,
          render: (value) => {
            const key = typeof value === "string" ? catalogByType.get(value)?.labelKey : undefined;
            return key ? t(key, { defaultValue: String(value ?? "") }) : String(value ?? "—");
          },
        },
        {
          title: t("system.settings.authProvider.userType"),
          dataIndex: "userType",
          width: 180,
          render: (value) => {
            const surfaces = surfacesFor(value);
            return surfaces.length
              ? surfaces.map((surface) => t(SURFACE_LABEL_KEYS[surface])).join(" / ")
              : "—";
          },
        },
        {
          title: t("system.settings.authProvider.clientId"),
          dataIndex: "clientId",
          width: 200,
        },
        {
          title: t("system.settings.authProvider.callbackUrl"),
          dataIndex: "callbackUrl",
          // 1.5× the provider column; a long URL truncates inside this cell and
          // the copy icon stays pinned at the right edge.
          width: 240,
          render: (value) => {
            const text = value == null ? "" : String(value);
            if (!text) return "—";
            return (
              <span
                style={{
                  alignItems: "center",
                  display: "flex",
                  gap: 4,
                  minWidth: 0,
                }}
              >
                <span style={{ flex: "1 1 auto", minWidth: 0 }}>
                  <TableEllipsisTip title={text}>{text}</TableEllipsisTip>
                </span>
                <Typography.Text
                  copyable={{ text }}
                  style={{ flex: "0 0 auto", fontSize: 12 }}
                />
              </span>
            );
          },
        },
        {
          title: t("system.settings.authProvider.sort"),
          dataIndex: "sort",
          width: 100,
        },
        {
          title: t("system.settings.authProvider.remark"),
          dataIndex: "remark",
          width: 200,
          render: (value) => (value ? String(value) : "—"),
        },
        { title: t("common.status"), dataIndex: "enabled", width: 100, align: "center" },
      ]}
      rowActions={[
        {
          icon: <PlugZap size={16} />,
          label: t("system.settings.authProvider.testConnection"),
          reload: false,
          onClick: async (row) => {
            try {
              await runConnectionTest(Number(row.id));
            } catch {
              // Request layer toasts transport/permission failures.
            }
          },
        },
      ]}
      fields={fields}
    />
    </>
  );
};

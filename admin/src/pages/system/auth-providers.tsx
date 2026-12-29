import { useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import type { ReactNode } from "react";
import { Modal, Typography } from "antd";
import { CheckCircleFilled, ClockCircleOutlined, CloseCircleFilled, LoadingOutlined } from "@ant-design/icons";
import { PlugZap } from "lucide-react";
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
 * Available types, their account surface (admin/member/both), endpoint defaults
 * and extra fields come from the backend catalog, which is filtered by the
 * enabled login plugins. The account-surface selector narrows the vendor list;
 * the stored userType is always the intrinsic surface declared by the chosen
 * vendor (a dual-surface vendor serves both and stays one row). When only one
 * provider is available the type and userType selectors disappear and the form
 * is locked to that single capability.
 * The vendor label also comes from the catalog: there is no custom name field,
 * and on submit the localized catalog label is stored in the legacy `name`
 * column so public APIs and audit snapshots keep a human-readable fallback.
 * client_secret is stored encrypted and echoed back on edit.
 */

type FieldChangeHelpers = {
  setFieldValue: (name: string, value: unknown) => void;
};

type UserType = AuthProviderCatalogItem["userType"];

const USER_TYPE_LABEL_KEYS: Record<UserType, string> = {
  admin: "system.settings.authProvider.userTypeAdmin",
  member: "system.settings.authProvider.userTypeMember",
  both: "system.settings.authProvider.userTypeBoth",
};

/** A dual-surface vendor matches every surface filter; others match only theirs. */
function servesUserType(vendorUserType: UserType, selected: UserType): boolean {
  return vendorUserType === selected || vendorUserType === "both";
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
  const only = catalog.length === 1 ? catalog[0] : undefined;
  const offeredUserTypes = useMemo<UserType[]>(() => {
    const types: UserType[] = [];
    if (catalog.some((item) => item.userType === "admin" || item.userType === "both")) {
      types.push("admin");
    }
    if (catalog.some((item) => item.userType === "member" || item.userType === "both")) {
      types.push("member");
    }
    if (catalog.some((item) => item.userType === "both")) {
      types.push("both");
    }
    return types;
  }, [catalog]);
  const allConfigured =
    catalog.length === 0 ||
    (catalog.length > 0 && catalog.every((item) => configuredTypes.includes(item.providerType)));
  const defaultValues = useMemo(() => {
    const base: Record<string, unknown> = { sort: 0, enabled: true };
    base.userType = only?.userType ?? offeredUserTypes[0] ?? "admin";
    if (only) {
      base.providerType = only.providerType;
      base.authorizationUrl = only.defaults?.authorizeUrl ?? "";
      base.tokenUrl = only.defaults?.tokenUrl ?? "";
      base.userInfoUrl = only.defaults?.userInfoUrl ?? "";
      base.scopes = only.defaults?.scopes ?? "";
    }
    return base;
  }, [only, offeredUserTypes]);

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
    const resolved = typeof type === "string" ? type : only?.providerType;
    return !!resolved && (catalogByType.get(resolved)?.fields ?? []).includes("agentId");
  };

  // Used only as the legacy `name` column value; vendor labels shown to users
  // always resolve from the catalog/i18n instead of admin-entered free text.
  const vendorLabel = (type: unknown): string => {
    const resolved = typeof type === "string" ? type : only?.providerType;
    if (!resolved) return "";
    const labelKey = catalogByType.get(resolved)?.labelKey;
    return labelKey ? t(labelKey, { defaultValue: resolved }) : resolved;
  };

  const fields: FieldConfig[] = useMemo(() => {
    const result: FieldConfig[] = [];
    if (catalog.length > 1 && offeredUserTypes.length > 1) {
      result.push({
        key: "userType",
        label: t("system.settings.authProvider.userType"),
        required: true,
        selectAsDropdown: true,
        type: "select",
        disabledOnEdit: true,
        options: offeredUserTypes.map((value) => ({
          label: t(USER_TYPE_LABEL_KEYS[value]),
          value,
        })),
        onChange: (_value, helpers: FieldChangeHelpers) => {
          helpers.setFieldValue("providerType", undefined);
          helpers.setFieldValue("authorizationUrl", "");
          helpers.setFieldValue("tokenUrl", "");
          helpers.setFieldValue("userInfoUrl", "");
          helpers.setFieldValue("scopes", "");
          helpers.setFieldValue("agentId", "");
        },
      });
    }
    if (catalog.length > 1) {
      result.push({
        key: "providerType",
        label: t("system.settings.authProvider.typeLabel"),
        required: true,
        selectAsDropdown: true,
        type: "select",
        dependencies: ["userType"],
        optionDependencies: ["userType"],
        optionFallback: { value: undefined },
        optionLoader: async ({ values }) => {
          const selected = (values.userType ?? offeredUserTypes[0] ?? "admin") as UserType;
          return catalog
            .filter((item) => servesUserType(item.userType, selected))
            .map((item) => ({
              label: t(item.labelKey, { defaultValue: item.providerType }),
              value: item.providerType,
            }));
        },
        onChange: (value, helpers: FieldChangeHelpers) => {
          const spec = typeof value === "string" ? catalogByType.get(value) : undefined;
          const defaults = spec?.defaults;
          // The stored account surface is intrinsic to the selected vendor;
          // echo it back so the form never suggests a different stored value.
          if (spec) helpers.setFieldValue("userType", spec.userType);
          helpers.setFieldValue("authorizationUrl", defaults?.authorizeUrl ?? "");
          helpers.setFieldValue("tokenUrl", defaults?.tokenUrl ?? "");
          helpers.setFieldValue("userInfoUrl", defaults?.userInfoUrl ?? "");
          helpers.setFieldValue("scopes", defaults?.scopes ?? "");
          helpers.setFieldValue("agentId", "");
        },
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
  }, [catalog, catalogByType, offeredUserTypes, only, t]);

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
      mapSubmitValues={(values) => {
        const name = vendorLabel(values.providerType);
        return name ? { ...values, name } : values;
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
          width: 150,
          render: (value) =>
            value === "member"
              ? t("system.settings.authProvider.userTypeMember")
              : value === "both"
                ? t("system.settings.authProvider.userTypeBoth")
                : t("system.settings.authProvider.userTypeAdmin"),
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

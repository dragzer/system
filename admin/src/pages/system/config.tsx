import { ListPagePanel } from "@/components/ListPagePanel";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { useSearchParams } from "react-router-dom";
import {
  Button,
  Card,
  Input,
  InputNumber,
  Segmented,
  Select,
  Tabs,
  Tooltip,
  message,
} from "antd";
import { Save } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  listConfigsApi,
  updateConfigApi,
  type ResourceRecord,
} from "@/api/system";
import { Page } from "@/components/Page";
import {
  configNumberBounds,
  isConfigFieldRequired,
  validateConfigFieldValue,
} from "@/utils/config-form-validation";
import { SwitchSettingRow } from "@/components/SwitchSettingRow";
import { StorageConfigPage } from "./storage-config";
import { MailConfigPage } from "./mail-config";
import { MailTemplatePage } from "./mail-template";
import { SmsConfigPage } from "./sms-config";
import { SmsTemplatePage } from "./sms-template";
import { AuthProviderPage } from "./auth-providers";
import { LoginConfigPage } from "./login-config";
import { usePluginsStore } from "@/stores/plugins";

/** Config groups shown under each 配置管理 tab.
 * Basic site identity lives on 租户设置; security policy stays platform-only. */
const CONFIG_TAB_GROUPS = {
  website: ["security"],
} as const;

const CONFIG_GROUP_LABELS: Record<string, string> = {
  security: "system.settings.config.groups.security",
  mail: "system.settings.config.groups.mail",
};

/** Unit suffix after numeric inputs, matching the settings form mock. */
const CONFIG_UNITS: Record<string, string> = {
  "security.captcha.ttlMinutes": "system.settings.config.units.minutes",
  "security.login.maxAttempts": "system.settings.config.units.times",
  "security.login.lockMinutes": "system.settings.config.units.minutes",
  "security.password.minLength": "system.settings.config.units.chars",
  "security.inviteTtlHours": "system.settings.config.units.hours",
};

/** Config keys rendered as a read-only Select (fixed enum, no free-text input). */
const CONFIG_SELECT_OPTIONS: Record<string, { labelKey: string; value: string }[]> = {
  "password.reset.mode": [
    { labelKey: "system.settings.config.passwordResetModes.off", value: "off" },
    { labelKey: "system.settings.config.passwordResetModes.sms", value: "sms" },
    { labelKey: "system.settings.config.passwordResetModes.email", value: "email" },
  ],
  // 0 = off; 1/2/3 = the three captcha styles.
  "security.captcha.type": [
    { labelKey: "system.settings.config.captchaTypes.off", value: "0" },
    { labelKey: "system.settings.config.captchaTypes.slide", value: "1" },
    { labelKey: "system.settings.config.captchaTypes.click", value: "2" },
    { labelKey: "system.settings.config.captchaTypes.rotate", value: "3" },
  ],
};

/** Config keys rendered as a segmented control (value is a fixed enum). */
const CONFIG_SEGMENTED_OPTIONS: Record<string, { labelKey: string; value: string }[]> = {
  // Matches platform/mailer: implicit TLS or STARTTLS upgrade. The port is
  // derived from this choice (465 / 587) when the operator switches.
  "mail.smtp.encryption": [
    { labelKey: "system.settings.config.mailEncryptions.tls", value: "tls" },
    { labelKey: "system.settings.config.mailEncryptions.starttls", value: "starttls" },
  ],
};

/** Short always-visible examples shown under config controls (not placeholders). */
const CONFIG_FIELD_EXTRAS: Record<string, string> = {
  "password.reset.mode": "system.settings.config.fieldExtras.passwordResetMode",
  "security.inviteTtlHours": "system.settings.config.fieldExtras.inviteTtlHours",
  "mail.smtp.host": "system.settings.config.mailPlaceholders.host",
  "mail.smtp.username": "system.settings.config.mailPlaceholders.username",
  "mail.smtp.password": "system.settings.config.mailPlaceholders.password",
};

/** Preferred field order for platform-owned security and mail keys. */
const CONFIG_KEY_ORDER = [
  "password.reset.mode",
  "security.captcha.type",
  "security.captcha.ttlMinutes",
  "security.password.minLength",
  "security.login.maxAttempts",
  "security.login.lockMinutes",
  "security.inviteTtlHours",
  "mail.smtp.encryption",
  "mail.smtp.host",
  "mail.smtp.port",
  "mail.smtp.username",
  "mail.smtp.password",
] as const;

/** Config keys retired from the settings form; kept out of the UI even if a
 * legacy row still exists in an older database. */
const HIDDEN_CONFIG_KEYS = new Set([
  "security.captcha.enabled",
  "system.name",
  // Mail is enabled by a complete host + SMTP account; the old on/off switch,
  // invite-link origin and hand-entered sender fields are no longer exposed.
  // Basic site identity is edited on 租户设置.
  "mail.smtp.enabled",
  "mail.invite.baseUrl",
  "mail.smtp.from",
  "mail.smtp.fromName",
  "system.dateTimeFormat",
  "system.copyright",
  "system.companyName",
  "system.companySiteLink",
  "system.icp",
  "system.icpLink",
]);

/** Config keys shown only when login captcha verification is enabled. */
const CAPTCHA_ENABLED_ONLY_KEYS = new Set(["security.captcha.ttlMinutes"]);

/** Optional fields that do not carry the required asterisk. */
const CONFIG_NO_REQUIRED_KEYS = new Set<string>();

function sortConfigRows(rows: ResourceRecord[]) {
  const rank = new Map(CONFIG_KEY_ORDER.map((key, index) => [key, index]));
  return [...rows].sort((left, right) => {
    const leftKey = String(left.key ?? left.configKey ?? "");
    const rightKey = String(right.key ?? right.configKey ?? "");
    const leftRank = rank.get(leftKey as (typeof CONFIG_KEY_ORDER)[number]);
    const rightRank = rank.get(rightKey as (typeof CONFIG_KEY_ORDER)[number]);
    if (leftRank != null && rightRank != null) return leftRank - rightRank;
    if (leftRank != null) return -1;
    if (rightRank != null) return 1;
    return leftKey.localeCompare(rightKey);
  });
}

function configValue(row: ResourceRecord) {
  return String(row.value ?? row.configValue ?? "");
}

function configType(row: ResourceRecord) {
  return String(row.valueType ?? row.type ?? "string");
}

function isSecretConfig(row: ResourceRecord) {
  return (
    row.isSecret === true ||
    row.isSecret === 1 ||
    row.is_secret === true ||
    row.is_secret === 1 ||
    row.sensitive === true ||
    row.sensitive === 1
  );
}

function parseBooleanConfigValue(value: string) {
  return value === "true" || value === "1";
}

function ConfigField({
  row,
  value,
  onChange,
  onChangeKey,
  error,
}: {
  row: ResourceRecord;
  value: string;
  onChange: (next: string) => void;
  onChangeKey?: (key: string, next: string) => void;
  error?: string;
}) {
  const { t } = useTranslation();
  const key = String(row.key);
  const label = String(row.name || key);
  const inputId = `config-${key}`;
  const type = configType(row);
  const unit = CONFIG_UNITS[key];
  const configExtraKey = CONFIG_FIELD_EXTRAS[key];
  const configExtraValues = { year: new Date().getFullYear() };
  const fieldExtra = configExtraKey
    ? t(configExtraKey, configExtraValues)
    : undefined;
  const selectOptions = CONFIG_SELECT_OPTIONS[key];
  const segmentedOptions = CONFIG_SEGMENTED_OPTIONS[key];
  const controlStatus = error ? ("error" as const) : undefined;

  let control: ReactNode;
  if (type === "boolean") {
    control = (
      <SwitchSettingRow
        aria-label={label}
        checked={parseBooleanConfigValue(value)}
        descriptionOff={t("crud.switchDisabledSummary")}
        descriptionOn={t("crud.switchEnabledSummary")}
        id={inputId}
        title={label}
        onChange={(checked) => onChange(String(checked))}
      />
    );
  } else if (selectOptions) {
    // Read-only enum: a plain Select (no showSearch, no mode="tags") so the
    // value can only be picked from the fixed list, never typed in.
    control = (
      <Select
        aria-label={label}
        className="full-width"
        id={inputId}
        status={controlStatus}
        options={selectOptions.map((option) => ({
          value: option.value,
          label: t(option.labelKey),
        }))}
        value={value || selectOptions[0]?.value}
        onChange={(next) => onChange(String(next))}
      />
    );
  } else if (segmentedOptions) {
    // Segmented wins over the generic number input: a fixed enum stored as a
    // non-numeric value (e.g. SMTP encryption) is edited as a small choice set.
    control = (
      <Segmented
        aria-label={label}
        className="config-form-segmented"
        id={inputId}
        options={segmentedOptions.map((option) => ({
          value: option.value,
          label: t(option.labelKey),
        }))}
        value={value || segmentedOptions[0]?.value}
        onChange={(next) => {
          const choice = String(next);
          onChange(choice);
          // Encryption and port are one decision: TLS is implicit on 465,
          // STARTTLS upgrades on 587.
          if (key === "mail.smtp.encryption") {
            onChangeKey?.("mail.smtp.port", choice === "starttls" ? "587" : "465");
          }
        }}
      />
    );
  } else if (type === "number") {
    const numberBounds = configNumberBounds(key);
    control = (
      <InputNumber
        suffix={unit ? t(unit) : undefined}
        aria-label={label}
        id={inputId}
        max={numberBounds.max}
        min={numberBounds.min}
        status={controlStatus}
        precision={0}
        style={{ width: "100%" }}
        value={value === "" ? null : Number(value)}
        onChange={(next) => onChange(next == null ? "" : String(next))}
      />
    );
  } else if (isSecretConfig(row)) {
    control = (
      <Input.Password
        aria-label={label}
        id={inputId}
        status={controlStatus}
        value={value}
        visibilityToggle={value !== ""}
        onChange={(event) => onChange(event.target.value)}
      />
    );
  } else {
    control = (
      <Input
        aria-label={label}
        id={inputId}
        status={controlStatus}
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    );
  }
  if (type === "boolean") {
    return (
      <div className="config-form-field config-form-field--wide config-form-field--switch">
        <div className="config-form-control">
          {control}
          {fieldExtra ? (
            <div className="config-form-extra">{fieldExtra}</div>
          ) : null}
          {error ? (
            <div className="config-form-error" role="alert">
              {error}
            </div>
          ) : null}
        </div>
      </div>
    );
  }

  return (
    <div
      className={`config-form-field${key === "mail.smtp.encryption" ? " config-form-field--wide" : ""}`}
    >
      <div className="config-form-label-wrap">
        <label className="config-form-label" htmlFor={inputId}>
          {!CONFIG_NO_REQUIRED_KEYS.has(key) ? (
            <span aria-hidden className="config-form-required">*</span>
          ) : null}
          {label}
        </label>
      </div>
      <div className="config-form-control">
        {control}
        {fieldExtra ? (
          <div className="config-form-extra">{fieldExtra}</div>
        ) : null}
        {error ? (
          <div className="config-form-error" role="alert">
            {error}
          </div>
        ) : null}
      </div>
    </div>
  );
}

export function ConfigFormPanel({
  groups,
  headerTabs,
}: {
  groups: readonly string[];
  headerTabs?: ReactNode;
}) {
  const { t, i18n } = useTranslation();
  const [items, setItems] = useState<ResourceRecord[]>([]);
  const [values, setValues] = useState<Record<string, string>>({});
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [saving, setSaving] = useState(false);
  const savedValuesRef = useRef<Record<string, string>>({});
  const groupSet = useRef(new Set(groups));
  groupSet.current = new Set(groups);
  const load = useCallback(async () => {
    // One round-trip for every group the tab owns; empty group would return
    // every config including ones that belong to other tabs.
    const batches = await Promise.all(groups.map((group) => listConfigsApi(group)));
    const data = batches.flat().filter((item) => groupSet.current.has(String(item.group)));
    setItems(data);
    const next = Object.fromEntries(
      data.map((item) => [String(item.key), configValue(item)]),
    );
    setValues(next);
    savedValuesRef.current = next;
  }, [groups]);
  useEffect(() => {
    void load();
  }, [load]);
  // Captcha validity is meaningless when verification is off (security.captcha.type = 0).
  const hiddenKeys = new Set(HIDDEN_CONFIG_KEYS);
  const captchaType = values["security.captcha.type"];
  if (captchaType === "0" || captchaType === "") {
    for (const key of CAPTCHA_ENABLED_ONLY_KEYS) hiddenKeys.add(key);
  }
  const dirtyKeys = items
    .map((item) => String(item.key))
    .filter(
      (key) =>
        !hiddenKeys.has(key) &&
        (savedValuesRef.current[key] ?? "") !== (values[key] ?? ""),
    );
  const clearFieldError = (key: string) => {
    setFieldErrors((current) => {
      if (!current[key]) return current;
      const next = { ...current };
      delete next[key];
      return next;
    });
  };

  const collectFieldErrors = () => {
    const next: Record<string, string> = {};
    for (const row of items) {
      const key = String(row.key ?? row.configKey);
      if (hiddenKeys.has(key)) continue;
      if (!groupSet.current.has(String(row.group))) continue;
      const required = isConfigFieldRequired(key, {
        noRequiredKeys: CONFIG_NO_REQUIRED_KEYS,
        valueType: configType(row),
      });
      const message = validateConfigFieldValue(key, values[key] ?? "", {
        label: String(row.name || key),
        valueType: configType(row),
        isSecret: isSecretConfig(row),
        required,
        t,
      });
      if (message) next[key] = message;
    }
    return next;
  };

  const saveAll = async () => {
    if (dirtyKeys.length === 0) return;
    const validationErrors = collectFieldErrors();
    if (Object.keys(validationErrors).length > 0) {
      setFieldErrors(validationErrors);
      return;
    }
    setFieldErrors({});
    setSaving(true);
    try {
      for (const key of dirtyKeys) {
        const value = values[key] ?? "";
        await updateConfigApi(key, value);
        savedValuesRef.current = { ...savedValuesRef.current, [key]: value };
      }
      const { useSystemConfigStore } = await import("@/stores/system-config");
      void useSystemConfigStore.getState().refresh();
      void message.success(i18n.t("common.saveSuccess"));
    } finally {
      setSaving(false);
    }
  };
  return (
    <Card className="table-card resource-grid-card fit-list config-form-card">
      <ListPagePanel
        headerTabs={headerTabs}
        toolbar={{
          afterTools: (
            <Tooltip title={t("common.save")}>
              <Button
                aria-label={t("common.save")}
                disabled={dirtyKeys.length === 0}
                icon={<Save size={15} />}
                loading={saving}
                type="text"
                onClick={() => void saveAll()}
              />
            </Tooltip>
          ),
        }}
      >
        <div className="config-form-body">
          {groups.map((group) => {
            const rows = items.filter((item) => {
              const key = String(item.key ?? item.configKey);
              if (String(item.group) !== group) return false;
              if (hiddenKeys.has(key)) return false;
              return true;
            });
            if (rows.length === 0) return null;
            return (
              <section className="config-form-section" id={`config-group-${group}`} key={group}>
                <h3 className="config-form-section-title">
                  {t(CONFIG_GROUP_LABELS[group] ?? group)}
                </h3>
                <div className="config-form-grid">
                  {sortConfigRows(rows).map((row) => {
                    const key = String(row.key);
                    return (
                      <ConfigField
                        key={key}
                        error={fieldErrors[key]}
                        onChange={(next) => {
                          clearFieldError(key);
                          setValues((current) => ({ ...current, [key]: next }));
                        }}
                        onChangeKey={(otherKey, next) => {
                          clearFieldError(otherKey);
                          setValues((current) => ({ ...current, [otherKey]: next }));
                        }}
                        row={row}
                        value={values[key] ?? ""}
                      />
                    );
                  })}
                </div>
              </section>
            );
          })}
        </div>
      </ListPagePanel>
    </Card>
  );
}

type ConfigTab =
  | "website"
  | "mail"
  | "mail-template"
  | "storage"
  | "sms"
  | "sms-template"
  | "social"
  | "login";

function parseConfigTab(value: string | null): ConfigTab {
  return value === "mail" ||
    value === "mail-template" ||
    value === "storage" ||
    value === "sms" ||
    value === "sms-template" ||
    value === "social" ||
    value === "login"
    ? value
    : "website";
}

export function ConfigPage() {
  const { t } = useTranslation();
  const [searchParams, setSearchParams] = useSearchParams();
  // 社交登录由 social 插件提供：插件未启用时整个社交配置入口一并隐藏，
  // 后端目录接口同样会按启用插件过滤，保持两端一致。
  const socialEnabled = usePluginsStore((state) => state.enabled.includes("social"));
  const [activeTab, setActiveTabState] = useState<ConfigTab>(() =>
    parseConfigTab(searchParams.get("tab")),
  );
  // `searchParams` reflects the current location even when this page is reused
  // from the keep-alive cache, so sync the active tab from it instead of only
  // initializing on mount.
  useEffect(() => {
    setActiveTabState(parseConfigTab(searchParams.get("tab")));
  }, [searchParams]);
  const setActiveTab = useCallback(
    (key: ConfigTab) => {
      setActiveTabState(key);
      const next = new URLSearchParams(searchParams);
      if (key === "website") next.delete("tab");
      else next.set("tab", key);
      setSearchParams(next, { replace: true });
    },
    [searchParams, setSearchParams],
  );
  // URL 直达 ?tab=social 但插件已停用：回落到网站配置而不是渲染空页。
  useEffect(() => {
    if (activeTab === "social" && !socialEnabled) setActiveTab("website");
  }, [activeTab, socialEnabled, setActiveTab]);
  // Group switch sits flush atop the settings card.
  const groupTabs = (
    <Tabs
      activeKey={activeTab}
      items={[
        { key: "website", label: t("system.settings.config.tabs.website") },
        { key: "storage", label: t("system.settings.config.tabs.storage") },
        ...(socialEnabled
          ? [{ key: "social", label: t("system.settings.config.tabs.social") }]
          : []),
        { key: "login", label: t("system.settings.config.tabs.login") },
        { key: "mail", label: t("system.settings.config.tabs.mail") },
        {
          key: "mail-template",
          label: t("system.settings.config.tabs.mailTemplate"),
        },
        { key: "sms", label: t("system.settings.config.tabs.sms") },
        {
          key: "sms-template",
          label: t("system.settings.config.tabs.smsTemplate"),
        },
      ]}
      onChange={(key) => setActiveTab(key as ConfigTab)}
      size="small"
      tabBarStyle={{ marginBottom: 0 }}
    />
  );
  return (
    <Page title={t("system.settings.config.title")}>
      {activeTab === "website" ? (
        <ConfigFormPanel groups={CONFIG_TAB_GROUPS.website} headerTabs={groupTabs} />
      ) : null}
      {activeTab === "storage" ? <StorageConfigPage headerTabs={groupTabs} /> : null}
      {activeTab === "social" && socialEnabled ? (
        <AuthProviderPage headerTabs={groupTabs} />
      ) : null}
      {activeTab === "login" ? <LoginConfigPage headerTabs={groupTabs} /> : null}
      {activeTab === "mail" ? <MailConfigPage headerTabs={groupTabs} /> : null}
      {activeTab === "mail-template" ? (
        <MailTemplatePage headerTabs={groupTabs} />
      ) : null}
      {activeTab === "sms" ? <SmsConfigPage headerTabs={groupTabs} /> : null}
      {activeTab === "sms-template" ? (
        <SmsTemplatePage headerTabs={groupTabs} />
      ) : null}
    </Page>
  );
}

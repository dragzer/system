import { useCallback } from "react";
import { Space, Tag, Tooltip } from "antd";
import { CircleAlert } from "lucide-react";
import { useTranslation } from "react-i18next";
import { listLoginLogsApi } from "@/api/system";
import {
  DataTablePage,
  type DataTableQuery,
} from "@/components/DataTablePage";
import {
  useLoginMethodLabel,
  useLoginMethodOptions,
} from "@/hooks/useLoginMethodLabel";
import { sessionDevice, sessionBrowser } from './online-users';

// OAuth sign-in failures are stored as message IDs in sys_login_log; map them
// to the localized auth messages. Plain-text reasons pass through unchanged.
const REASON_KEYS: Record<string, string> = {
  "oauth_audit.reason.binding_required": "reasonBindingRequired",
  "oauth_audit.reason.not_bound": "reasonNotBound",
  "oauth_audit.reason.account_disabled": "reasonAccountDisabled",
  "oauth_audit.reason.resolve_failed": "reasonResolveFailed",
};

export function LoginLogPage() {
  const { t } = useTranslation();
  const loginMethodLabel = useLoginMethodLabel();
  const methodOptions = useLoginMethodOptions();
  const load = useCallback((q: DataTableQuery) => {
    const filters = q.filters ?? {};
    return listLoginLogsApi({
      page: q.page,
      pageSize: q.pageSize,
      username: String(filters.username ?? ""),
      ip: String(filters.ip ?? ""),
      loginMethod: String(filters.loginMethod ?? ""),
      loginFrom: String(filters.loginFrom ?? ""),
      loginTo: String(filters.loginTo ?? ""),
      success: typeof filters.success === "boolean" ? filters.success : undefined,
    });
  }, []);
  return (
    <DataTablePage
      title={t("system.security.loginLog")}
      hideKeyword
      loadData={load}
      searchFilters={[
        {
          key: "username",
          label: t("system.security.account"),
          width: 140,
        },
        {
          key: "ip",
          label: t("system.security.ipAddress"),
          width: 150,
        },
        {
          key: "loginMethod",
          label: t("system.security.loginMethod"),
          type: "select",
          options: methodOptions,
          width: 150,
        },
        {
          key: "success",
          label: t("system.security.result"),
          type: "select",
          options: [
            { label: t("common.success"), value: true },
            { label: t("common.failed"), value: false },
          ],
          width: 120,
        },
        {
          key: "loginAt",
          label: t("system.security.loginTimeRange"),
          type: "dateRange",
          rangeKeys: ["loginFrom", "loginTo"],
          width: 280,
        },
      ]}
      columns={[
        { title: t("system.security.account"), dataIndex: "username" },
        { title: t("system.security.nickname"), dataIndex: "nickname" },
        {
          title: t("system.security.loginMethod"),
          key: "loginMethod",
          render: (_, row) => loginMethodLabel(row.loginMethod),
        },
        { title: t("system.security.ipAddress"), dataIndex: "ip" },
        { title: t("system.security.ipLocation"), dataIndex: "location" },
        {
          title: t("system.security.device"),
          key: "device",
          render: (_, row) => sessionDevice(row),
        },
        {
          title: t("system.security.browser"),
          key: "browser",
          render: (_, row) => sessionBrowser(row),
        },
        {
          title: t("system.security.loginAt"),
          dataIndex: "createdAt",
          // The timestamp must stay fully readable instead of being clipped by
          // the table's fixed layout.
          width: 180,
          ellipsis: false,
        },
        {
          title: t("system.security.result"),
          key: "result",
          // Status tag (plus the failure-reason icon) needs less room than the
          // other columns; keep it compact so the timestamp keeps its width.
          width: 110,
          render: (_, row) => {
            const success = row.success === true || row.success === "true";
            const rawReason = String(row.failureReason ?? "").trim();
            const reason = REASON_KEYS[rawReason]
              ? t(`system.security.oauthAudit.${REASON_KEYS[rawReason]}`)
              : rawReason;
            return (
              <Space size={8}>
                <Tag color={success ? "success" : "error"}>
                  {success ? t("common.success") : t("common.failed")}
                </Tag>
                {!success && reason ? (
                  <Tooltip title={reason} trigger={["hover", "focus"]}>
                    <span
                      aria-label={`${t("system.security.failureReason")}: ${reason}`}
                      style={{ cursor: "pointer", display: "inline-flex" }}
                      tabIndex={0}
                    >
                      <CircleAlert aria-hidden size={14} />
                    </span>
                  </Tooltip>
                ) : null}
              </Space>
            );
          },
        },
      ]}
    />
  );
}

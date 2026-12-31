import { useCallback } from "react";
import { Modal } from "antd";
import { CheckCircleFilled, CloseCircleFilled } from "@ant-design/icons";
import { useTranslation } from "react-i18next";
import type { ConnectionTestCheck, ConnectionTestResult } from "@/api/system";

type TestStatus = "testing" | "ok" | "fail";

const STATUS: Record<TestStatus, { color: string; track: string }> = {
  testing: { color: "#1677ff", track: "#e6f4ff" },
  ok: { color: "#52c41a", track: "#f6ffed" },
  fail: { color: "#ff4d4f", track: "#fff1f" },
};

const RING_SIZE = 76;
const PRIMARY_CHECK_KEY = "reachability";

function primaryCheck(result: ConnectionTestResult): ConnectionTestCheck | undefined {
  const checks = result.checks ?? [];
  if (checks.length === 0) return undefined;
  // A failed step carries the actionable detail; prefer it over a passed one.
  return checks.find((item) => !item.ok)
    ?? checks.find((item) => item.key === PRIMARY_CHECK_KEY)
    ?? checks[0];
}

/**
 * Horizontal ring-status dialog shared by every "test connection" action.
 *
 * Opens in a spinning state, then updates the same modal in place once the
 * probe resolves. Failure details come from the probe's check so the operator
 * sees the technical reason without relying on a separate global error toast.
 * The dialog stays dismissible while probing and skips the update if closed.
 */
export function useConnectionTest(i18nKey: string) {
  const { t } = useTranslation();
  const [modal, contextHolder] = Modal.useModal();

  const runConnectionTest = useCallback(
    async (probe: () => Promise<ConnectionTestResult>) => {
      const copy = {
        testing: t(`${i18nKey}.testing`),
        testingHint: t(`${i18nKey}.testingHint`),
        testSuccess: t(`${i18nKey}.testSuccess`),
        testPassHint: t(`${i18nKey}.testPassHint`),
        testFailed: t(`${i18nKey}.testFailed`),
        testFailHint: t(`${i18nKey}.testFailHint`),
        gotIt: t(`${i18nKey}.gotIt`),
      };
      const headings: Record<TestStatus, string> = {
        testing: copy.testing,
        ok: copy.testSuccess,
        fail: copy.testFailed,
      };
      const hints: Record<TestStatus, string> = {
        testing: copy.testingHint,
        ok: copy.testPassHint,
        fail: copy.testFailHint,
      };
      const renderModal = (status: TestStatus, detail = "") => {
        const s = STATUS[status];
        const hint = status === "fail" && detail ? detail : hints[status];
        return (
          <div style={{ alignItems: "center", display: "flex", gap: 22, padding: "10px 2px 6px 0" }}>
            <style>{"@keyframes dzb-conn-spin{to{transform:rotate(360deg)}}"}</style>
            <div style={{ flex: `0 0 ${RING_SIZE}px`, height: RING_SIZE, position: "relative", width: RING_SIZE }}>
              <svg
                height={RING_SIZE}
                style={status === "testing"
                  ? { animation: "dzb-conn-spin 1s linear infinite", transformOrigin: "center" }
                  : undefined}
                viewBox={`0 0 ${RING_SIZE} ${RING_SIZE}`}
                width={RING_SIZE}
              >
                <circle cx={RING_SIZE / 2} cy={RING_SIZE / 2} fill="none" r={31} stroke={s.track} strokeWidth={7} />
                <circle
                  cx={RING_SIZE / 2}
                  cy={RING_SIZE / 2}
                  fill="none"
                  r={31}
                  stroke={s.color}
                  strokeDasharray={status === "testing" ? "58 195" : undefined}
                  strokeLinecap="round"
                  strokeWidth={7}
                />
              </svg>
              {status !== "testing" ? (
                <span
                  style={{
                    alignItems: "center",
                    color: s.color,
                    display: "flex",
                    fontSize: 30,
                    inset: 0,
                    justifyContent: "center",
                    position: "absolute",
                  }}
                >
                  {status === "ok" ? <CheckCircleFilled /> : <CloseCircleFilled />}
                </span>
              ) : null}
            </div>
            <div style={{ minWidth: 0 }}>
              <div style={{ color: "#262626", fontSize: 18, fontWeight: 700 }}>{headings[status]}</div>
              <div
                style={{
                  color: status === "fail" ? "#ff4d4f" : "#8c8c8c",
                  fontSize: 13,
                  marginTop: 6,
                  wordBreak: "break-all",
                }}
              >
                {hint}
              </div>
            </div>
          </div>
        );
      };
      let closed = false;
      const instance = modal.info({
        centered: true,
        closable: true,
        content: renderModal("testing"),
        icon: null,
        maskClosable: false,
        okButtonProps: { style: { borderRadius: 10, fontWeight: 600, height: 40, minWidth: 96 } },
        okText: copy.gotIt,
        onOk: () => {
          closed = true;
        },
        onCancel: () => {
          closed = true;
        },
        title: null,
        width: 480,
      });
      try {
        const result = await probe();
        const check = primaryCheck(result);
        const passed = check ? check.ok : result.ok;
        if (!closed) instance.update({ content: renderModal(passed ? "ok" : "fail", check?.detail ?? "") });
      } catch {
        // The request layer already toasts transport/permission failures; resolve
        // out of the loading state.
        if (!closed) instance.update({ content: renderModal("fail") });
      }
    },
    [modal, t, i18nKey],
  );

  return { runConnectionTest, contextHolder };
}

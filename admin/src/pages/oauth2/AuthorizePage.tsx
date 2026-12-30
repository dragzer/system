import { useCallback, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { useTranslation } from "react-i18next";
import { Alert, Button, Card, Space, Typography, message } from "antd";
import { apiPost } from "@/api/request";

/** OAuth2 authorization consent screen (/oauth2/authorize).
 *
 * The browser is sent here by GET /api/oauth2/authorize. This page carries the
 * signed-in user's Bearer token, calls POST /api/oauth2/authorize with the
 * original query parameters, and follows the returned redirect.
 */
export function AuthorizePage() {
  const { t } = useTranslation();
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");

  const loginHref = `/auth/login?redirect=${encodeURIComponent(
    `/oauth2/authorize?${searchParams.toString()}`,
  )}`;

  const clientID = searchParams.get("client_id") ?? "";
  const redirectURI = searchParams.get("redirect_uri") ?? "";
  const scope = searchParams.get("scope") || "user_info";
  const state = searchParams.get("state") ?? "";
  let host = redirectURI;
  try {
    host = new URL(redirectURI).host;
  } catch {
    // Show the raw value when it is not a parseable URL; backend rejects it.
  }

  const submit = useCallback(
    async (approved: boolean) => {
      setSubmitting(true);
      setError("");
      try {
        const result = await apiPost<{ redirect: string }>("/oauth2/authorize", {
          responseType: "code",
          clientId: clientID,
          redirectUri: redirectURI,
          scope,
          state,
          approved,
        });
        if (result?.redirect) {
          window.location.href = result.redirect;
        }
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
        message.error(t("oauth2Authorize.failed"));
      } finally {
        setSubmitting(false);
      }
    },
    [clientID, redirectURI, scope, state, t],
  );

  return (
    <div className="auth-page-shell">
      <Card title={t("oauth2Authorize.title")} style={{ maxWidth: 480, margin: "80px auto" }}>
        <Space direction="vertical" size={16} style={{ width: "100%" }}>
          <Typography.Text>{t("oauth2Authorize.intro", { clientId: clientID })}</Typography.Text>
          <Typography.Text type="secondary">
            {t("oauth2Authorize.redirect", { host })}
          </Typography.Text>
          <Typography.Text type="secondary">
            {t("oauth2Authorize.scopes", { scope })}
          </Typography.Text>
          {error ? <Alert type="error" showIcon message={error} /> : null}
          <Space>
            <Button type="primary" loading={submitting} onClick={() => void submit(true)}>
              {t("oauth2Authorize.approve")}
            </Button>
            <Button disabled={submitting} onClick={() => void submit(false)}>
              {t("oauth2Authorize.deny")}
            </Button>
          </Space>
        </Space>
      </Card>
    </div>
  );
}

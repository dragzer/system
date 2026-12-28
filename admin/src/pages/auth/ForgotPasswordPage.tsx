import { useEffect, useRef, useState } from 'react';
import { Alert, Button, Form, Input, Spin } from 'antd';
import type { AxiosError } from 'axios';
import { Check, LogIn, Mail, Smartphone, UserRound } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router-dom';
import {
  confirmPasswordResetApi,
  loginChallengeApi,
  sendPasswordResetCodeApi,
  type PasswordResetChannel,
} from '@/api/auth';
import { AuthLoginActionSurface, authToast } from '@/components/auth/AuthToast';
import { ResetCaptchaModal } from '@/components/auth/ResetCaptchaModal';
import { ValidatedFormItem } from '@/components/FormItemLabel';
import { AuthLayout, AuthTitle } from '@/layout/AuthLayout';
import type { ApiEnvelope } from '@/types';
import {
  asciiCredentialFromInput,
  emailError,
  formValidator,
  mobileError,
  passwordError,
} from '@/utils/user-validation';

type ForgotValues = { target: string; code: string; newPassword: string; confirmPassword: string };

const DEFAULT_MIN_LENGTH = 8;

function maskEmail(value: string) {
  const [local, domain] = value.split('@');
  if (!local || !domain) return value;
  if (local.length <= 2) return `${local[0] ?? ''}***@${domain}`;
  return `${local.slice(0, 1)}***${local.slice(-1)}@${domain}`;
}

function maskMobile(value: string) {
  if (value.length < 7) return value;
  return `${value.slice(0, 3)}****${value.slice(-4)}`;
}

function extractErrorMessage(err: unknown, fallback: string): string {
  const envelope = (err as AxiosError<ApiEnvelope<unknown>>).response?.data;
  if (envelope?.message) return envelope.message;
  if (err instanceof Error && err.message) return err.message;
  return fallback;
}

/**
 * Public self-service password recovery (方案 1: verification code + new password
 * in one submission). The channel (SMS vs email) is decided server-side in
 * 网站配置 → 密码找回 and delivered through GET /auth/login-challenge's
 * passwordResetChannel. When the channel is '' (off or selected channel not
 * enabled), the page shows a notice instead of a form even on direct URL access.
 */
export function ForgotPasswordPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [form] = Form.useForm<ForgotValues>();

  const [loading, setLoading] = useState(true);
  const [channel, setChannel] = useState<PasswordResetChannel>('');
  const [captchaRequired, setCaptchaRequired] = useState(false);
  const [minLength, setMinLength] = useState(DEFAULT_MIN_LENGTH);

  const [cooldown, setCooldown] = useState(0);
  const [sending, setSending] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [doneInfo, setDoneInfo] = useState<{ username: string; target: string } | null>(null);

  const [captchaOpen, setCaptchaOpen] = useState(false);
  const [captchaSubmitting, setCaptchaSubmitting] = useState(false);
  const pendingTargetRef = useRef('');

  useEffect(() => {
    let cancelled = false;
    void loginChallengeApi('')
      .then((result) => {
        if (cancelled) return;
        const nextChannel = result.passwordResetChannel;
        setChannel(nextChannel === 'sms' || nextChannel === 'email' ? nextChannel : '');
        setCaptchaRequired(Boolean(result.captchaRequired));
        if (typeof result.passwordMinLength === 'number' && result.passwordMinLength > 0) {
          setMinLength(result.passwordMinLength);
        }
      })
      .catch(() => {
        if (!cancelled) setChannel('');
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    if (cooldown <= 0) return undefined;
    const timer = window.setInterval(() => {
      setCooldown((current) => (current <= 1 ? 0 : current - 1));
    }, 1000);
    return () => window.clearInterval(timer);
  }, [cooldown > 0]);

  const performSend = async (target: string, captchaId?: string, captchaCode?: string) => {
    const result = await sendPasswordResetCodeApi({ target, captchaId, captchaCode });
    setCooldown(result.cooldownSeconds && result.cooldownSeconds > 0 ? result.cooldownSeconds : 60);
  };

  const handleSendClick = async () => {
    let target = '';
    try {
      const values = await form.validateFields(['target']);
      target = values.target.trim();
    } catch {
      return; // client-side field validation message already rendered under the input
    }
    if (captchaRequired) {
      pendingTargetRef.current = target;
      setCaptchaOpen(true);
      return;
    }
    setSending(true);
    try {
      await performSend(target);
    } catch (err) {
      authToast.error(extractErrorMessage(err, t('requestFailed')));
    } finally {
      setSending(false);
    }
  };

  const handleCaptchaSubmit = async (captchaId: string, captchaCode: string) => {
    setCaptchaSubmitting(true);
    try {
      await performSend(pendingTargetRef.current, captchaId, captchaCode);
      setCaptchaOpen(false);
    } catch (err) {
      // Close the puzzle; the toast overlays the action surface so panel and
      // input widths never shift. Clicking 获取验证码 again opens a fresh puzzle.
      setCaptchaOpen(false);
      authToast.error(extractErrorMessage(err, t('requestFailed')));
    } finally {
      setCaptchaSubmitting(false);
    }
  };

  const submit = async (values: ForgotValues) => {
    setSubmitting(true);
    try {
      const result = await confirmPasswordResetApi({
        target: values.target.trim(),
        code: values.code.trim(),
        newPassword: values.newPassword,
      });
      setDoneInfo({ username: result.username ?? '', target: values.target.trim() });
    } catch (err) {
      authToast.error(extractErrorMessage(err, t('requestFailed')));
    } finally {
      setSubmitting(false);
    }
  };

  if (loading) {
    return (
      <AuthLayout>
        <div className="startup-loading">
          <Spin size="large" />
        </div>
      </AuthLayout>
    );
  }

  const subtitle =
    channel === 'sms'
      ? t('auth.passwordReset.subtitleSms')
      : channel === 'email'
        ? t('auth.passwordReset.subtitleEmail')
        : t('auth.passwordReset.subtitle');

  if (channel !== 'sms' && channel !== 'email') {
    return (
      <AuthLayout>
        <div className="auth-form-card auth-reset-card">
          <AuthTitle subtitle={subtitle} title={t('auth.passwordReset.title')} />
          <Alert showIcon title={t('auth.passwordReset.closedTitle')} description={t('auth.passwordReset.closedDesc')} type="warning" />
          <div className="auth-links">
            <Link to="/auth/login">{t('auth.passwordReset.backToLogin')}</Link>
          </div>
        </div>
      </AuthLayout>
    );
  }

  if (doneInfo !== null) {
    const hasSummary = Boolean(doneInfo.username || doneInfo.target);
    return (
      <AuthLayout>
        <div className="auth-form-card auth-oauth-result-card is-success">
          <AuthTitle subtitle={subtitle} title={t('auth.passwordReset.title')} />
          <div aria-live="polite" className="auth-oauth-result-panel" role="status">
            <div aria-hidden className="auth-oauth-result-emblem">
              <Check size={24} strokeWidth={2.6} />
            </div>
            <h3 className="auth-oauth-result-title">{t('auth.passwordReset.successTitle')}</h3>
            <p className="auth-oauth-result-hint">{t('auth.passwordReset.successDesc')}</p>
            {hasSummary ? (
              <dl className="auth-oauth-result-details">
                {doneInfo.username ? (
                  <div className="auth-oauth-result-detail-row">
                    <dt>
                      <UserRound size={14} />
                      {t('auth.passwordReset.successAccountLabel')}
                    </dt>
                    <dd>
                      <span className="auth-oauth-result-identity-value">{doneInfo.username}</span>
                    </dd>
                  </div>
                ) : null}
                {doneInfo.target ? (
                  <div className="auth-oauth-result-detail-row">
                    <dt>
                      {channel === 'sms' ? <Smartphone size={14} /> : <Mail size={14} />}
                      {channel === 'sms' ? t('auth.passwordReset.successBoundSmsLabel') : t('auth.passwordReset.successBoundEmailLabel')}
                    </dt>
                    <dd>
                      <span className="auth-oauth-result-identity-value">
                        {channel === 'sms' ? maskMobile(doneInfo.target) : maskEmail(doneInfo.target)}
                      </span>
                    </dd>
                  </div>
                ) : null}
              </dl>
            ) : null}
          </div>
          <AuthLoginActionSurface>
            <Button
              block
              className="auth-login-submit auth-oauth-result-submit"
              onClick={() => navigate('/auth/login')}
              size="large"
              type="primary"
            >
              <span className="auth-login-submit-inner">
                {t('auth.passwordReset.goToPrefix')}
                <LogIn aria-hidden size={16} />
                {t('auth.oauthResultDestLogin')}
              </span>
            </Button>
          </AuthLoginActionSurface>
        </div>
      </AuthLayout>
    );
  }

  const targetLabel = channel === 'sms' ? t('auth.passwordReset.targetSmsLabel') : t('auth.passwordReset.targetEmailLabel');
  const targetPlaceholder = channel === 'sms' ? t('auth.passwordReset.targetSmsPlaceholder') : t('auth.passwordReset.targetEmailPlaceholder');

  return (
    <AuthLayout>
      <div className="auth-form-card auth-reset-card">
        <AuthTitle subtitle={subtitle} title={t('auth.passwordReset.title')} />
        <Form
          form={form}
          layout="vertical"
          requiredMark={false}
          onFinish={(values) => void submit(values)}
        >
          <ValidatedFormItem
            name="target"
            rules={[
              { required: true, message: channel === 'sms' ? t('auth.passwordReset.targetSmsRequired') : t('auth.passwordReset.targetEmailRequired') },
              { validator: formValidator((value) => (channel === 'sms' ? mobileError(value) : emailError(value))) },
            ]}
          >
            <Input
              aria-label={targetLabel}
              autoComplete={channel === 'sms' ? 'tel' : 'email'}
              maxLength={channel === 'sms' ? 32 : 255}
              placeholder={targetPlaceholder}
              size="large"
            />
          </ValidatedFormItem>
          <div className="auth-reset-code-row">
            <Form.Item name="code" rules={[{ required: true, message: t('auth.passwordReset.codeRequired') }]}>
              <Input
                aria-label={t('auth.passwordReset.codeLabel')}
                autoComplete="one-time-code"
                id="password-reset-code-input"
                inputMode="numeric"
                maxLength={6}
                placeholder={t('auth.passwordReset.codePlaceholder')}
                size="large"
              />
            </Form.Item>
            <Button size="large" disabled={cooldown > 0} loading={sending} onClick={() => void handleSendClick()}>
              {cooldown > 0 ? t('auth.passwordReset.resendIn', { seconds: cooldown }) : t('auth.passwordReset.sendCode')}
            </Button>
          </div>
          <ValidatedFormItem
            getValueFromEvent={asciiCredentialFromInput}
            name="newPassword"
            rules={[
              { required: true, message: t('auth.passwordRequired') },
              { validator: formValidator((value) => passwordError(value ?? '', minLength)) },
            ]}
          >
            <Input.Password
              aria-label={t('auth.passwordReset.newPasswordLabel')}
              autoComplete="new-password"
              maxLength={64}
              placeholder={t('auth.passwordReset.newPasswordPlaceholder')}
              size="large"
            />
          </ValidatedFormItem>
          <ValidatedFormItem
            dependencies={['newPassword']}
            getValueFromEvent={asciiCredentialFromInput}
            name="confirmPassword"
            rules={[
              { required: true, message: t('auth.passwordReset.confirmPasswordRequired') },
              ({ getFieldValue }) => ({
                validator: async (_rule, value?: string) => {
                  if (value === getFieldValue('newPassword')) return;
                  throw new Error(t('auth.passwordReset.passwordMismatch'));
                },
              }),
            ]}
          >
            <Input.Password
              aria-label={t('auth.passwordReset.confirmPasswordLabel')}
              autoComplete="new-password"
              maxLength={64}
              placeholder={t('auth.passwordReset.confirmPasswordPlaceholder')}
              size="large"
            />
          </ValidatedFormItem>
          <AuthLoginActionSurface>
            <Button block className="auth-login-submit" htmlType="submit" loading={submitting} size="large" type="primary">
              {t('auth.passwordReset.confirmSubmit')}
            </Button>
          </AuthLoginActionSurface>
        </Form>
        <div className="auth-links">
          <Link to="/auth/login">{t('auth.passwordReset.backToLogin')}</Link>
        </div>
        <ResetCaptchaModal
          open={captchaOpen}
          submitting={captchaSubmitting}
          onCancel={() => setCaptchaOpen(false)}
          onSubmit={(id, code) => void handleCaptchaSubmit(id, code)}
        />
      </div>
    </AuthLayout>
  );
}

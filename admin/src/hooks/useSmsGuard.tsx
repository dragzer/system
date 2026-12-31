import { useCallback, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Modal } from 'antd';
import { useTranslation } from 'react-i18next';
import { getSmsStatusApi } from '@/api/system';
import { hasAccessByCodes } from '@/stores/access';
import { useSmsConfigured } from './useSmsConfigured';

/** Envelope-with-exclamation icon shown left of the SMS guard title. */
function SmsExclamationIcon() {
  return (
    <svg
      aria-hidden
      className="config-guard-title-icon"
      fill="none"
      viewBox="0 0 24 24"
      xmlns="http://www.w3.org/2000/svg"
    >
      <path
        d="M4 4h16a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1h-8.2L7 20.5V17H4a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1Zm1 2v9h14V6H5Z"
        fill="currentColor"
      />
      <path
        d="M12 8.5c.55 0 1 .45 1 1v3a1 1 0 1 1-2 0v-3c0-.55.45-1 1-1Zm0 7.2a1.15 1.15 0 1 1 0-2.3 1.15 1.15 0 0 1 0 2.3Z"
        fill="currentColor"
      />
    </svg>
  );
}

/** Capability to create a default SMS gateway, i.e. to resolve the guide. */
const SMS_CONFIG_CREATE_CODE = 'system:config:sms:create';
/**
 * Deep link that lands on the sms-config tab. Must use the menu route path,
 * not the component path: CachedViews resolves a page via
 * findMenu(menus, pathname), which matches `menu.path` (here `/platform/config`),
 * never `menu.component` (`/system/config/index`). No `create` flag: the
 * operator decides how to make SMS usable (create / set default / enable).
 * SMS configuration never redirects back to the guarded action; the operator
 * retries manually after saving.
 */
export const SMS_CONFIG_URL = '/platform/config?tab=sms';

interface UseSmsGuardOptions {
  /** Stable id used for the reason copy. */
  action: 'sendTest';
}

const REASON_KEYS: Record<UseSmsGuardOptions['action'], string> = {
  sendTest: 'common.smsGuardReason.sendTest',
};

/**
 * Guards an SMS-dependent action. When no default SMS gateway is configured,
 * it opens a guide dialog instead of running the action:
 *
 * - operators with `system:config:sms:create` get a "go configure" CTA that
 *   deep-links to the sms-config tab;
 * - everyone else gets the "contact admin" wording and no navigation.
 *
 * Saving an SMS config does not redirect back or automatically resume the
 * original operation; the operator returns and retries manually.
 */
export function useSmsGuard({ action }: UseSmsGuardOptions) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [guideOpen, setGuideOpen] = useState(false);

  const smsConfigured = useSmsConfigured();
  const canConfigure = hasAccessByCodes([SMS_CONFIG_CREATE_CODE]);

  const request = useCallback((run: () => void) => {
    void Promise.resolve(getSmsStatusApi())
      .then((status) => {
        if (status?.configured === true) {
          run();
          return;
        }
        setGuideOpen(true);
      })
      .catch(() => {
        // Keep the optimistic default; the backend remains the source of truth.
        run();
      });
  }, []);

  const closeGuide = useCallback(() => setGuideOpen(false), []);

  const goConfigure = useCallback(() => {
    setGuideOpen(false);
    navigate(SMS_CONFIG_URL);
  }, [navigate]);

  const modal = (
    <Modal
      destroyOnHidden
      okText={canConfigure ? t('common.smsGuardGoConfigure') : t('common.confirm')}
      onCancel={closeGuide}
      onOk={canConfigure ? goConfigure : closeGuide}
      open={guideOpen}
      title={
        <span className="config-guard-title">
          <SmsExclamationIcon />
          <span>{t('common.smsGuardTitle')}</span>
        </span>
      }
    >
      <p>{t(REASON_KEYS[action])}</p>
      <p className="config-guard-hint">{t('common.smsGuardHint')}</p>
    </Modal>
  );

  return { smsConfigured, request, modal };
}

import { useCallback, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Modal } from 'antd';
import { useTranslation } from 'react-i18next';
import { getMailStatusApi } from '@/api/system';
import { hasAccessByCodes } from '@/stores/access';
import { useMailConfigured } from './useMailConfigured';

/** Envelope-with-exclamation icon shown left of the mail guard title. */
function MailExclamationIcon() {
  return (
    <svg
      aria-hidden
      className="config-guard-title-icon"
      fill="none"
      viewBox="0 0 24 24"
      xmlns="http://www.w3.org/2000/svg"
    >
      <path
        d="M3 5h14a1 1 0 0 1 1 1v6.5h-2V7.4l-6 4.2-6-4.2V17h9v2H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1Zm7 4.6 5.6-3.9H4.4L10 9.6Z"
        fill="currentColor"
      />
      <path
        d="M19.5 13.5c.55 0 1 .45 1 1v4a1 1 0 0 1-2 0v-4c0-.55.45-1 1-1Zm0 8.2a1.15 1.15 0 1 1 0-2.3 1.15 1.15 0 0 1 0 2.3Z"
        fill="currentColor"
      />
    </svg>
  );
}

/**
 * Capability to create a default SMTP account, i.e. to resolve the guide. */
const MAIL_CONFIG_CREATE_CODE = 'system:config:mail:create';
/**
 * Deep link that lands on the mail-config tab. Must use the menu route path,
 * not the component path: CachedViews resolves a page via
 * findMenu(menus, pathname), which matches `menu.path` (here `/platform/config`),
 * never `menu.component` (`/system/config/index`). No `create` flag: the
 * operator decides how to make mail usable (create / set default / enable).
 * Mail configuration never redirects back to the guarded action; the operator
 * retries manually after saving.
 */
export const MAIL_CONFIG_URL = '/platform/config?tab=mail';

interface UseMailGuardOptions {
  /** Stable id used for the reason copy. */
  action: 'invite' | 'createTenant' | 'sendTest' | 'editEmail';
}

const REASON_KEYS: Record<UseMailGuardOptions['action'], string> = {
  invite: 'common.mailGuardReason.invite',
  createTenant: 'common.mailGuardReason.createTenant',
  sendTest: 'common.mailGuardReason.sendTest',
  editEmail: 'common.mailGuardReason.editEmail',
};

/**
 * Guards a mail-dependent action. When no default SMTP account is configured,
 * it opens a guide dialog instead of running the action:
 *
 * - operators with `system:config:mail:create` get a "go configure" CTA that
 *   deep-links to the mail-config tab;
 * - everyone else gets the "contact admin" wording and no navigation.
 *
 * Saving a mail config does not redirect back or automatically resume the
 * original operation; the operator returns and retries manually.
 */
export function useMailGuard({ action }: UseMailGuardOptions) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [guideOpen, setGuideOpen] = useState(false);

  const mailConfigured = useMailConfigured();
  const canConfigure = hasAccessByCodes([MAIL_CONFIG_CREATE_CODE]);

  const request = useCallback((run: () => void) => {
    void Promise.resolve(getMailStatusApi())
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
    navigate(MAIL_CONFIG_URL);
  }, [navigate]);

  const modal = (
    <Modal
      destroyOnHidden
      okText={canConfigure ? t('common.mailGuardGoConfigure') : t('common.confirm')}
      onCancel={closeGuide}
      onOk={canConfigure ? goConfigure : closeGuide}
      open={guideOpen}
      title={
        <span className="config-guard-title">
          <MailExclamationIcon />
          <span>{t('common.mailGuardTitle')}</span>
        </span>
      }
    >
      <p>{t(REASON_KEYS[action])}</p>
      <p className="config-guard-hint">{t('common.mailGuardHint')}</p>
    </Modal>
  );

  return { mailConfigured, request, modal };
}

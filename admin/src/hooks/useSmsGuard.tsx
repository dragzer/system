import { useCallback, useEffect, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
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
 * operator decides how to make SMS usable (create / set default / enable),
 * and any successful change re-probes and resumes once SMS is configured.
 */
export const SMS_CONFIG_URL = '/platform/config?tab=sms';
/** sessionStorage key carrying the action to resume after configuration. */
export const SMS_GUARD_RESUME_KEY = 'smsGuard:resume';
/** Router state key stamped on the return navigation to trigger auto-resume. */
export const SMS_GUARD_STATE_KEY = 'smsGuardResume';

interface SmsGuardResume {
  /** Path (with query) of the page that sent the operator to configure SMS. */
  from: string;
  /** Stable id of the operation to reopen on return. */
  action: string;
}

function readResume(): SmsGuardResume | null {
  try {
    const raw = sessionStorage.getItem(SMS_GUARD_RESUME_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<SmsGuardResume>;
    if (typeof parsed?.from !== 'string' || typeof parsed?.action !== 'string') return null;
    return { from: parsed.from, action: parsed.action };
  } catch {
    return null;
  }
}

function clearResume() {
  try {
    sessionStorage.removeItem(SMS_GUARD_RESUME_KEY);
  } catch {
    /* sessionStorage may be unavailable; resume is best-effort */
  }
}

function saveResume(resume: SmsGuardResume) {
  try {
    sessionStorage.setItem(SMS_GUARD_RESUME_KEY, JSON.stringify(resume));
  } catch {
    /* ignore: navigation still works, only auto-resume is lost */
  }
}

interface UseSmsGuardOptions {
  /** Stable id used both for the reason copy and the resume handshake. */
  action: 'sendTest';
  /** Reopen the guarded operation after a gateway is saved and we return. */
  onResume?: () => void;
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
 * The source path and action id are written to sessionStorage so that, after a
 * config is saved, the config page navigates back and stamps `smsGuardResume`
 * into router state. This hook consumes that state once and calls `onResume`,
 * reopening the exact operation the operator left off.
 */
export function useSmsGuard({ action, onResume }: UseSmsGuardOptions) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const location = useLocation();
  const [guideOpen, setGuideOpen] = useState(false);
  const probeRef = useRef(0);

  // Re-probe when the guide opens so a config saved in another tab is seen.
  const smsConfigured = useSmsConfigured(true, probeRef.current);
  const canConfigure = hasAccessByCodes([SMS_CONFIG_CREATE_CODE]);

  const resumeRef = useRef(onResume);
  resumeRef.current = onResume;

  // Auto-resume once when the config page sends us back with our action id.
  // Depend on location.key: every navigation gets a fresh key, so a keep-alive
  // page that never unmounted still observes the return.
  useEffect(() => {
    const state = location.state as { [SMS_GUARD_STATE_KEY]?: string } | null;
    if (state?.[SMS_GUARD_STATE_KEY] !== action) return;
    clearResume();
    resumeRef.current?.();
    navigate(location.pathname + location.search, { replace: true, state: null });
  }, [action, location.key, location.pathname, location.search, location.state, navigate]);

  const request = useCallback(
    (run: () => void) => {
      void Promise.resolve(getSmsStatusApi())
        .then((status) => {
          if (status?.configured === true) {
            run();
            return;
          }
          saveResume({ from: location.pathname + location.search, action });
          probeRef.current += 1;
          setGuideOpen(true);
        })
        .catch(() => {
          // Keep the optimistic default; the backend remains the source of truth.
          run();
        });
    },
    [action, location.pathname, location.search],
  );

  const closeGuide = useCallback(() => {
    clearResume();
    setGuideOpen(false);
  }, []);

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

/** Read the pending resume on the config page, without clearing it. */
export function takeSmsGuardResume(): SmsGuardResume | null {
  return readResume();
}

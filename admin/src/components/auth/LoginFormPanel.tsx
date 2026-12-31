import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
  type MouseEvent as ReactMouseEvent,
  type PointerEvent as ReactPointerEvent,
} from 'react';
import { Alert, Button, Checkbox, Divider, Form, Input, Modal, Tooltip } from 'antd';
import type { AxiosError } from 'axios';
import { ArrowRight, CheckCircle2, Loader2, Lock, RefreshCw, ShieldCheck, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link, useLocation, useNavigate } from 'react-router-dom';
import {
  getTenantContextApi,
  issueCaptchaApi,
  loginChallengeApi,
  publicAuthProvidersApi,
  startOAuthApi,
  type CaptchaKind,
  type LoginChallengeResult,
  type PasswordResetChannel,
} from '@/api/auth';
import { getSignupStatus } from '@/api/lifecycle';
import { AuthLoginActionSurface, authToast } from '@/components/auth/AuthToast';
import {
  ACCOUNT_LOCK_DURATION_MS,
  accountLockDurationMs,
  REMEMBER_ME_KEY,
} from '@/constants/auth';
import { AuthTitle } from '@/layout/AuthLayout';
import {
  LockCountdownText,
  LoginLockProgressBar,
  loginLockProgressScale,
  loginLockSurfaceStyle,
  readPersistedLoginLock,
  resolveLockTotalMs,
  resolveLockUntil,
  writePersistedLoginLock,
  clamp,
  type LoginLockPayload,
} from '@/pages/auth/login-lock';
import { useAccessStore } from '@/stores/access';
import { useAuthStore } from '@/stores/auth';
import { usePreferencesStore } from '@/stores/preferences';
import { SocialProviderIcon } from '@/pages/profile/SocialProviderIcon';
import type { ApiEnvelope } from '@/types';
import { PROVIDER_TYPE_LABEL_KEYS } from '@/utils/provider-label';
import { safeRedirectPath } from '@/utils/redirect';
import { asciiCredentialError, asciiCredentialFromInput, formValidator } from '@/utils/user-validation';

type OAuthProvider = { id: number; providerType: string };

type CaptchaChallenge = {
  captchaId: string;
  captchaType: CaptchaKind;
  imageBase64: string;
  pieceBase64: string;
  width: number;
  height: number;
  pieceSize: number;
  pieceTop: number;
  challengeLen: number;
};

type ClickPoint = { x: number; y: number };

type StageRect = { left: number; top: number; width: number; height: number };

/**
 * Index of the placed marker under the pointer, or -1. Hit testing runs in
 * screen pixels so the removable area matches the rendered marker size no
 * matter how the stage is scaled.
 */
function findClickPointIndex(
  points: ClickPoint[],
  clientX: number,
  clientY: number,
  rect: StageRect,
  logicalWidth: number,
  logicalHeight: number,
): number {
  if (rect.width <= 0 || rect.height <= 0 || logicalWidth <= 0 || logicalHeight <= 0) return -1;
  let nearest = -1;
  let nearestDist = CLICK_REMOVE_RADIUS_PX;
  points.forEach((point, index) => {
    const cx = rect.left + (point.x / logicalWidth) * rect.width;
    const cy = rect.top + (point.y / logicalHeight) * rect.height;
    const dist = Math.hypot(clientX - cx, clientY - cy);
    if (dist <= nearestDist) {
      nearestDist = dist;
      nearest = index;
    }
  });
  return nearest;
}

/** Pointer angle around the stage center, in degrees (-180, 180]. */
function pointerAngle(clientX: number, clientY: number, centerX: number, centerY: number): number {
  return (Math.atan2(clientY - centerY, clientX - centerX) * 180) / Math.PI;
}

/** Wrap an angle delta into (-180, 180] so crossing ±180° never jumps. */
function normalizeAngleDelta(delta: number): number {
  let next = delta;
  while (next > 180) next -= 360;
  while (next <= -180) next += 360;
  return next;
}

/** Fold any accumulated rotation into the [0, 360) range the backend expects. */
function normalizeAngle360(angle: number): number {
  return ((Math.round(angle) % 360) + 360) % 360;
}

type SlideFeedback = 'idle' | 'verifying' | 'success' | 'error';

const SLIDE_TRACK_WIDTH = 300;
const SLIDE_HANDLE_WIDTH = 38;
const SLIDE_KEYBOARD_STEP = 8;
const SLIDE_KEYBOARD_BIG_STEP = 24;
/** Degrees per rotation keyboard press / wheel beat. */
const ROTATE_KEYBOARD_STEP = 5;
const ROTATE_KEYBOARD_BIG_STEP = 30;
const ROTATE_WHEEL_STEP = 5;
/** Minimum accumulated rotation (degrees) before a drag counts as an answer. */
const ROTATE_MIN_ANSWER_DEG = 1;
/** Screen-pixel radius around a placed click marker that toggles it off. */
const CLICK_REMOVE_RADIUS_PX = 14;
/** Beat between picking the last character and auto-submitting the login. */
const CLICK_AUTO_SUBMIT_DELAY_MS = 1000;
const VERIFY_PASS_DELAY_MS = 900;
const EMPTY_FIELD_SHAKE_MS = 400;
/** How often the login page re-reads the public challenge policy while visible. */
const CHALLENGE_POLL_MS = 5_000;

export function LoginFormPanel() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const location = useLocation();
  const { login, loading } = useAuthStore();

  const authPageLayout = usePreferencesStore((state) => state.preferences.app.authPageLayout);
  const panelSide = authPageLayout.replace('panel-', '');
  const [form] = Form.useForm();
  const currentUsername = Form.useWatch<string>('username', form);
  const [remember, setRemember] = useState(false);
  const [providers, setProviders] = useState<OAuthProvider[]>([]);
  const [startingId, setStartingId] = useState<number>();
  const [lockUntil, setLockUntil] = useState<number | null>(() => readPersistedLoginLock()?.lockUntil ?? null);
  const [lockTotalMs, setLockTotalMs] = useState<number | null>(() => readPersistedLoginLock()?.lockTotalMs ?? null);
  const [lockedUsername, setLockedUsername] = useState<string | null>(() => readPersistedLoginLock()?.lockedUsername ?? null);
  const [configuredAccountLockMs, setConfiguredAccountLockMs] = useState(ACCOUNT_LOCK_DURATION_MS);
  /** Server lock/cooldown copy kept while the action stays disabled. */
  const [now, setNow] = useState(() => Date.now());
  const [captchaRequired, setCaptchaRequired] = useState(false);
  const [modalOpen, setModalOpen] = useState(false);
  const [captcha, setCaptcha] = useState<CaptchaChallenge | null>(null);
  const [captchaExpiresAt, setCaptchaExpiresAt] = useState(0);
  const [captchaLoading, setCaptchaLoading] = useState(false);
  const [expired, setExpired] = useState(false);
  const [slideX, setSlideX] = useState(0);
  const [draggingSlide, setDraggingSlide] = useState(false);
  // Rotation is driven by direct manipulation on the stage: an accumulated
  // angle (may exceed [0,360) while dragging; folded only when submitted).
  const [rotateAngle, setRotateAngle] = useState(0);
  const [draggingRotate, setDraggingRotate] = useState(false);
  const [clickPoints, setClickPoints] = useState<ClickPoint[]>([]);
  const [hoverPointIndex, setHoverPointIndex] = useState<number | null>(null);
  const [feedback, setFeedback] = useState<SlideFeedback>('idle');
  const [tenantName, setTenantName] = useState('');
  const [signupEnabled, setSignupEnabled] = useState(false);
  const [passwordResetChannel, setPasswordResetChannel] = useState<PasswordResetChannel>('');
  const [, forceScaleRefresh] = useState(0);
  const [shakeFields, setShakeFields] = useState({ username: false, password: false });
  const [challengeSyncTick, setChallengeSyncTick] = useState(0);

  const dragStart = useRef<{ clientX: number; base: number } | null>(null);
  const rotateStageRef = useRef<HTMLDivElement>(null);
  const rotateDrag = useRef<{
    accumulated: number;
    base: number;
    centerX: number;
    centerY: number;
    lastAngle: number;
  } | null>(null);
  const shakeTimerRef = useRef<number | null>(null);
  const trackRef = useRef<HTMLDivElement>(null);
  const handleRef = useRef<HTMLButtonElement>(null);
  const confirmChallengeRef = useRef<() => void>(() => {});
  const focusPendingRef = useRef(false);
  const credentialsRef = useRef<{ password: string; username: string } | null>(null);
  const submittingRef = useRef(false);
  const committingRef = useRef(false);
  const refreshSeqRef = useRef(0);
  const challengeSeqRef = useRef(0);
  const captchaRequiredRef = useRef(false);
  const mountedRef = useRef(true);
  const successTimerRef = useRef<number | null>(null);
  const errorRefreshTimerRef = useRef<number | null>(null);
  const clickAutoSubmitTimerRef = useRef<number | null>(null);
  /** A failed captcha answer refreshes only once the lock/cool-down countdown ends. */
  const errorRefreshPendingRef = useRef(false);

  // Lockout is per-account on the backend (failedCount is tracked by username).
  // Only block the account that was actually locked; switching to another
  // username must not inherit the previous account's lock/cooldown.
  const lockedForCurrentAccount = lockedUsername === null
    || (currentUsername ?? '').trim().toLowerCase() === lockedUsername.trim().toLowerCase();
  const locked = lockUntil !== null && lockUntil > now && lockedForCurrentAccount;
  const lockRemaining = locked && lockUntil ? Math.max(0, lockUntil - now) : 0;
  const lockProgressRatio = locked ? loginLockProgressScale(lockRemaining, lockTotalMs) : null;
  const lockSurfaceStyle = loginLockSurfaceStyle(lockProgressRatio);
  const verifying = modalOpen && captchaRequired;
  const lockedRef = useRef(locked);
  lockedRef.current = locked;
  captchaRequiredRef.current = captchaRequired;
  const showLockCountdown = locked && lockRemaining > 0;
  const getScale = useCallback(() => {
    const renderedWidth = trackRef.current?.clientWidth || SLIDE_TRACK_WIDTH;
    const logicalWidth = captcha?.width || SLIDE_TRACK_WIDTH;
    // The stage is stretched to the field width, so allow up-scaling to keep
    // the piece aligned with the (logically 300px wide) puzzle image.
    return clamp(renderedWidth / logicalWidth, 0.1, 4);
  }, [captcha]);

  const scale = getScale();
  // Login slide and captcha modal share the same grip width/style.
  const handleWidth = SLIDE_HANDLE_WIDTH;
  const slideMax = Math.max(0, Math.round(((trackRef.current?.clientWidth || SLIDE_TRACK_WIDTH) - handleWidth) / scale * 10) / 10);

  const isExpired = useCallback(() => (
    captchaExpiresAt > 0 && Date.now() >= captchaExpiresAt
  ), [captchaExpiresAt]);

  const clearClickAutoSubmit = useCallback(() => {
    if (clickAutoSubmitTimerRef.current !== null) {
      window.clearTimeout(clickAutoSubmitTimerRef.current);
      clickAutoSubmitTimerRef.current = null;
    }
  }, []);

  const resetRotate = useCallback(() => {
    rotateDrag.current = null;
    setDraggingRotate(false);
    setRotateAngle(0);
  }, []);

  const refreshCaptcha = useCallback(async (force = false): Promise<boolean> => {
    if (lockedRef.current && !force) return false;
    if (errorRefreshTimerRef.current !== null) {
      window.clearTimeout(errorRefreshTimerRef.current);
      errorRefreshTimerRef.current = null;
    }
    clearClickAutoSubmit();
    errorRefreshPendingRef.current = false;
    const seq = ++refreshSeqRef.current;
    setCaptchaLoading(true);
    setSlideX(0);
    setDraggingSlide(false);
    resetRotate();
    setFeedback('idle');
    setExpired(false);
    setClickPoints([]);
    setHoverPointIndex(null);
    dragStart.current = null;
    try {
      const result = await issueCaptchaApi();
      if (seq !== refreshSeqRef.current || !mountedRef.current) return false;
      setCaptcha({
        captchaId: result.captchaId,
        captchaType: result.captchaType,
        imageBase64: result.imageBase64,
        pieceBase64: result.pieceBase64,
        width: result.width,
        height: result.height,
        pieceSize: result.pieceSize,
        pieceTop: result.pieceTop,
        challengeLen: result.challengeLen ?? 0,
      });
      setCaptchaExpiresAt(Date.now() + Math.max(1, result.expiresIn) * 1000);
      return true;
    } catch {
      if (seq !== refreshSeqRef.current || !mountedRef.current) return false;
      setCaptcha(null);
      setCaptchaExpiresAt(0);
      setFeedback('error');
      // The backend refuses to mint a puzzle once verification is switched off;
      // re-read the policy so the modal can close and the slider takes over.
      setChallengeSyncTick((tick) => tick + 1);
      return false;
    } finally {
      if (seq === refreshSeqRef.current && mountedRef.current) setCaptchaLoading(false);
    }
  }, [clearClickAutoSubmit, resetRotate]);

  // Open the verification modal (the captcha itself is issued lazily here so a
  // normal sign-in never pays for a puzzle the backend did not ask for).
  const openCaptchaModal = useCallback(async (force = true): Promise<boolean> => {
    setCaptchaRequired(true);
    setModalOpen(true);
    return refreshCaptcha(force);
  }, [refreshCaptcha]);

  // Drop every piece of captcha state: pending refreshes, timers and the
  // credentials parked for the modal. Used both by the modal's close actions
  // and when the backend turns captcha verification off mid-session.
  const resetCaptchaSession = useCallback(() => {
    if (errorRefreshTimerRef.current !== null) {
      window.clearTimeout(errorRefreshTimerRef.current);
      errorRefreshTimerRef.current = null;
    }
    clearClickAutoSubmit();
    errorRefreshPendingRef.current = false;
    // Invalidate any in-flight issueCaptcha response so it cannot repopulate
    // the puzzle after the modal is gone.
    refreshSeqRef.current += 1;
    dragStart.current = null;
    setModalOpen(false);
    setCaptcha(null);
    setCaptchaExpiresAt(0);
    setSlideX(0);
    setDraggingSlide(false);
    resetRotate();
    setClickPoints([]);
    setHoverPointIndex(null);
    setFeedback('idle');
    setExpired(false);
    setCaptchaLoading(false);
    credentialsRef.current = null;
  }, [clearClickAutoSubmit, resetRotate]);

  const closeCaptchaModal = useCallback(() => {
    if (submittingRef.current || feedback === 'verifying' || feedback === 'success') return;
    resetCaptchaSession();
  }, [feedback, resetCaptchaSession]);

  const applyChallenge = useCallback((result: LoginChallengeResult) => {
    const nextRequired = Boolean(result.captchaRequired);
    const previousRequired = captchaRequiredRef.current;
    captchaRequiredRef.current = nextRequired;
    if (previousRequired && !nextRequired) {
      // 验证码样式被切换为「关闭验证」：收起可能正打开的验证码窗口，
      // 登录入口改由无验证码的滑块控件承载。
      resetCaptchaSession();
    } else if (!previousRequired && nextRequired) {
      // 重新开启验证码：滑块只属于无验证码登录，清掉拖动进度并切回「登录」按钮。
      dragStart.current = null;
      setDraggingSlide(false);
      setSlideX(0);
      resetRotate();
      setFeedback('idle');
    }
    setCaptchaRequired(nextRequired);
    setPasswordResetChannel(result.passwordResetChannel === 'sms' || result.passwordResetChannel === 'email' ? result.passwordResetChannel : '');
    if (typeof result.lockMinutes === 'number' && result.lockMinutes > 0) {
      setConfiguredAccountLockMs(accountLockDurationMs(result.lockMinutes));
    }
  }, [resetCaptchaSession, resetRotate]);

  const loadChallenge = useCallback(async (username: string, options?: { silent?: boolean }) => {
    const seq = ++challengeSeqRef.current;
    try {
      const result = await loginChallengeApi(username);
      if (seq !== challengeSeqRef.current || !mountedRef.current) return;
      applyChallenge(result);
    } catch {
      if (seq !== challengeSeqRef.current || !mountedRef.current) return;
      if (!options?.silent) {
        // Fail closed: when login-challenge cannot be read, keep the entry hidden.
        setPasswordResetChannel('');
      }
    }
  }, [applyChallenge]);

  // 通用登录错误统一走认证胶囊 toast；验证码 invalid/expired 仍由滑块内联反馈处理。
  const showLoginError = useCallback((message: string) => {
    if (!message) return;
    authToast.error(message);
  }, []);

  const markExpired = useCallback(() => {
    clearClickAutoSubmit();
    setExpired(true);
    setSlideX(0);
    resetRotate();
    setClickPoints([]);
    setHoverPointIndex(null);
    setFeedback('idle');
  }, [clearClickAutoSubmit, resetRotate]);

  // Every captcha kind reports its answer as JSON: slider offset, ordered click
  // points or the rotation angle accumulated from direct drag on the stage.
  // Null means the user has not solved it yet.
  const buildCaptchaCode = useCallback((
    slideXValue: number = slideX,
    rotateValue: number = rotateAngle,
  ): string | null => {
    if (!captcha) return null;
    if (captcha.captchaType === 'click') {
      if (captcha.challengeLen <= 0 || clickPoints.length !== captcha.challengeLen) return null;
      return JSON.stringify({ points: clickPoints.map((point) => [point.x, point.y]) });
    }
    if (captcha.captchaType === 'rotate') {
      if (Math.abs(rotateValue) < ROTATE_MIN_ANSWER_DEG) return null;
      return JSON.stringify({ angle: normalizeAngle360(rotateValue) });
    }
    if (slideXValue <= 0) return null;
    return JSON.stringify({ x: Math.round(slideXValue), y: captcha.pieceTop });
  }, [captcha, clickPoints, rotateAngle, slideMax, slideX]);

  const submit = async (
    values: { password: string; username: string },
    slideOverride?: number,
    rotateOverride?: number,
  ) => {
    if (submittingRef.current || lockedRef.current) return;
    const effectiveX = slideOverride ?? slideX;
    const captchaCode = captchaRequired ? buildCaptchaCode(effectiveX, rotateOverride) : null;
    const slideReady = captchaRequired ? captchaCode !== null : effectiveX >= slideMax - 2;
    if (!slideReady) {
      showLoginError(t(captchaRequired ? 'auth.captchaRequired' : 'auth.slideToLogin'));
      setSlideX(0);
      setFeedback('idle');
      return;
    }
    if (captchaRequired && (expired || isExpired())) {
      markExpired();
      return;
    }

    submittingRef.current = true;
    setFeedback('verifying');
    try {
      const home = await login({
        username: values.username,
        password: values.password,
        deviceName: navigator.userAgent,
        captchaId: captchaRequired ? captcha?.captchaId : undefined,
        captchaCode: captchaRequired ? captchaCode ?? undefined : undefined,
      });
      localStorage.setItem(REMEMBER_ME_KEY, remember ? values.username : '');
      const user = useAccessStore.getState().userInfo;
      if (user?.nickname) {
        authToast.success(t('auth.loginSuccessDesc', { name: user.nickname }));
      } else {
        authToast.success(t('auth.loginSuccess'));
      }

      const target = safeRedirectPath(new URLSearchParams(location.search).get('redirect'), home);
      if (captchaRequired) {
        // Keep the modal up so the user actually sees "Verification passed",
        // then hand off to the app. Non-captcha sign-in keeps the instant jump.
        setFeedback('success');
        successTimerRef.current = window.setTimeout(() => {
          if (mountedRef.current) navigate(target, { replace: true });
        }, VERIFY_PASS_DELAY_MS);
      } else {
        setFeedback('success');
        navigate(target, { replace: true });
      }
    } catch (error) {
      const ax = error as AxiosError<ApiEnvelope<LoginLockPayload>>;
      const envelope = ax.response?.data;
      const payload = envelope?.data;
      const isCaptchaFailure = envelope?.code === 40002;
      const captchaReason = isCaptchaFailure ? payload?.captchaError : undefined;
      // 锁定态由滑块/按钮上的倒计时面板承载；再叠一条红色 toast 会盖住倒计时。
      const isLockedOut = payload?.kind === 'lock';
      // Only business errors carry a lock/cooldown window. A transport failure
      // (offline, 502, 500) has no envelope and must not be dressed up as
      // "too many attempts" — nor persisted as one.
      const lockPayload = payload?.kind === 'lock' || payload?.kind === 'cooldown' ? payload : undefined;
      let lockWaitMs = 0;
      const errorText = envelope?.message || t('auth.loginFailed');
      // 40002 covers three cases. A wrong answer shows inline under the image;
      // an expired puzzle gets the refresh mask; neither raises a toast.
      if (captchaReason === 'required') {
        showLoginError(t('auth.captchaRequired'));
      } else if (captchaReason !== 'expired' && captchaReason !== 'invalid' && !isLockedOut) {
        showLoginError(errorText);
      }
      setSlideX(0);
      resetRotate();
      if (isLockedOut) {
        // 清掉先前的错误胶囊，避免残留在倒计时面板上
        authToast.clear();
      }
      if (lockPayload) {
        const until = resolveLockUntil(lockPayload);
        lockWaitMs = Math.max(0, until - Date.now());
        const totalMs = resolveLockTotalMs(lockPayload, configuredAccountLockMs);
        setLockUntil(until);
        setLockTotalMs(totalMs);
        setLockedUsername(values.username);
        writePersistedLoginLock({ lockUntil: until, lockTotalMs: totalMs, lockedUsername: values.username });
        setNow(Date.now());
      }
      if (captchaRequired && !isCaptchaFailure) {
        // Password/account errors belong to the form view; close the modal and
        // keep what was typed so the user can correct it.
        setModalOpen(false);
        setCaptcha(null);
        setCaptchaExpiresAt(0);
        setFeedback('idle');
        credentialsRef.current = null;
        // Re-assert toast after the modal tears down so copy is not stuck
        // behind the dialog paint for a frame (or cleared by host remount).
        if (!isLockedOut) {
          window.requestAnimationFrame(() => showLoginError(errorText));
        }
        return;
      }
      if (captchaReason === 'expired') {
        setExpired(true);
        setFeedback('idle');
      } else {
        setFeedback('error');
        if (payload?.captchaRequired || captchaRequired) {
          if (modalOpen) {
            if (captchaReason === 'invalid') {
              // Clear the failed picks right away so stale markers never linger
              // on the old image while the error copy and countdown are shown.
              setClickPoints([]);
              setHoverPointIndex(null);
              if (lockWaitMs > 0) {
                // Keep the inline failure text up until the lock/cool-down
                // countdown ends; the countdown-end effect swaps in a new puzzle.
                errorRefreshPendingRef.current = true;
              } else {
                // No cooldown reported: let the inline failure text read before
                // swapping the puzzle.
                errorRefreshTimerRef.current = window.setTimeout(() => { void refreshCaptcha(true); }, 1200);
              }
            } else {
              await refreshCaptcha();
            }
          } else {
            await openCaptchaModal(true);
          }
        }
      }
    } finally {
      submittingRef.current = false;
    }
  };

  /**
   * The modal only shows up once the user actually asks to verify, so a normal
   * sign-in never pays for a verification they did not ask for. The backend
   * still challenges every attempt when security.captcha.enabled is on.
   */
  const handleFormSubmit = (values: { password: string; username: string }) => {
    if (submittingRef.current || lockedRef.current) return;
    credentialsRef.current = values;
    if (!captchaRequired) {
      void submit(values);
      return;
    }
    focusPendingRef.current = true;
    void openCaptchaModal();
  };

  const showFieldErrorsAtTop = (errorFields?: { errors: string[] }[]) => {
    const first = errorFields?.find((field) => field.errors.length > 0)?.errors[0];
    showLoginError(first || t('auth.loginFailed'));
  };

  const focusLoginField = useCallback((name: 'username' | 'password') => {
    const instance = form.getFieldInstance(name) as { focus?: () => void } | null;
    if (instance?.focus) {
      instance.focus();
    } else {
      const autoComplete = name === 'username' ? 'username' : 'current-password';
      document
        .querySelector<HTMLInputElement>(`.auth-login-form input[autocomplete="${autoComplete}"]`)
        ?.focus();
    }
    void form.scrollToField(name);
  }, [form]);

  /** Shake empty fields, focus the first, and skip toast (login click or slide-to-login). */
  const focusFirstMissingCredential = useCallback((): boolean => {
    const { username, password } = form.getFieldsValue(['username', 'password']) as {
      username?: string;
      password?: string;
    };
    const emptyUsername = !(username ?? '').trim();
    const emptyPassword = !(password ?? '').trim();
    if (!emptyUsername && !emptyPassword) return false;

    if (shakeTimerRef.current !== null) {
      window.clearTimeout(shakeTimerRef.current);
    }
    setShakeFields({ username: emptyUsername, password: emptyPassword });
    shakeTimerRef.current = window.setTimeout(() => {
      setShakeFields({ username: false, password: false });
      shakeTimerRef.current = null;
    }, EMPTY_FIELD_SHAKE_MS);

    focusLoginField(emptyUsername ? 'username' : 'password');
    return true;
  }, [focusLoginField, form]);

  const handleSubmitClick = () => {
    if (submittingRef.current || lockedRef.current || captchaLoading || modalOpen) return;
    if (focusFirstMissingCredential()) return;
    void form.validateFields()
      .then((values) => handleFormSubmit(values as { password: string; username: string }))
      .catch((error: { errorFields?: { errors: string[] }[] }) => {
        showFieldErrorsAtTop(error.errorFields);
      });
  };

  const commitSlide = (finalX: number) => {
    if (committingRef.current || submittingRef.current || captchaLoading || locked || loading || feedback === 'success') {
      setSlideX(0);
      return;
    }
    if (captchaRequired) {
      if (!captcha) return;
      if (expired || isExpired()) {
        markExpired();
        return;
      }
      if (finalX <= 0) {
        setSlideX(0);
        return;
      }
    } else if (finalX < slideMax - 2) {
      setSlideX(0);
      return;
    }

    // Inside the modal the form is behind an overlay, so submit the credentials
    // kept from the moment "Start verification" was pressed.
    const pending = credentialsRef.current;
    if (!captchaRequired && !pending && focusFirstMissingCredential()) {
      setSlideX(0);
      setFeedback('idle');
      return;
    }

    committingRef.current = true;
    setSlideX(finalX);
    setFeedback('verifying');
    const finish = () => {
      committingRef.current = false;
    };
    if (pending) {
      void submit(pending, finalX).finally(finish);
      return;
    }
    void form.validateFields()
      .then((values) => submit(values as { password: string; username: string }, finalX))
      .catch((error: { errorFields?: { errors: string[] }[] }) => {
        showFieldErrorsAtTop(error.errorFields);
        setFeedback('idle');
        setSlideX(0);
      })
      .finally(finish);
  };

  const beginSlide = (event: ReactPointerEvent<HTMLButtonElement>) => {
    if (captchaLoading || locked || loading || submittingRef.current || feedback === 'success' || (captchaRequired && !captcha)) return;
    if (captchaRequired && (expired || isExpired())) {
      markExpired();
      return;
    }
    event.currentTarget.setPointerCapture(event.pointerId);
    dragStart.current = { clientX: event.clientX, base: slideX };
    setDraggingSlide(true);
    setFeedback('idle');
  };

  const moveSlide = (event: ReactPointerEvent<HTMLButtonElement>) => {
    const start = dragStart.current;
    if (!start || (captchaRequired && !captcha)) return;
    const delta = (event.clientX - start.clientX) / getScale();
    setSlideX(clamp(start.base + delta, 0, slideMax));
  };

  const endSlide = (event: ReactPointerEvent<HTMLButtonElement>) => {
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
    const start = dragStart.current;
    if (!start) {
      setSlideX(0);
      return;
    }
    const delta = (event.clientX - start.clientX) / getScale();
    const finalX = clamp(start.base + delta, 0, slideMax);
    dragStart.current = null;
    setDraggingSlide(false);
    commitSlide(finalX);
  };

  const cancelSlide = (event: ReactPointerEvent<HTMLButtonElement>) => {
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
    dragStart.current = null;
    setDraggingSlide(false);
    setSlideX(0);
    setFeedback('idle');
  };

  /** Release the rotation answer: same guards as commitSlide, angle instead of offset. */
  const commitRotate = (finalAngle: number) => {
    if (committingRef.current || submittingRef.current || captchaLoading || locked || loading || feedback === 'success') {
      resetRotate();
      return;
    }
    if (!captcha) return;
    if (expired || isExpired()) {
      markExpired();
      return;
    }
    if (Math.abs(finalAngle) < ROTATE_MIN_ANSWER_DEG) {
      resetRotate();
      return;
    }
    setRotateAngle(finalAngle);
    committingRef.current = true;
    setFeedback('verifying');
    const finish = () => {
      committingRef.current = false;
    };
    // Inside the modal the form is behind an overlay, so submit the credentials
    // parked when "Start verification" was pressed.
    const pending = credentialsRef.current;
    if (pending) {
      void submit(pending, undefined, finalAngle).finally(finish);
      return;
    }
    void form.validateFields()
      .then((values) => submit(values as { password: string; username: string }, undefined, finalAngle))
      .catch((error: { errorFields?: { errors: string[] }[] }) => {
        showFieldErrorsAtTop(error.errorFields);
        setFeedback('idle');
        resetRotate();
      })
      .finally(finish);
  };

  const beginRotate = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (captchaLoading || locked || loading || submittingRef.current
      || feedback === 'verifying' || feedback === 'success' || feedback === 'error' || (captchaRequired && !captcha)) return;
    if (captchaRequired && (expired || isExpired())) {
      markExpired();
      return;
    }
    const rect = event.currentTarget.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    event.currentTarget.setPointerCapture(event.pointerId);
    const centerX = rect.left + rect.width / 2;
    const centerY = rect.top + rect.height / 2;
    rotateDrag.current = {
      accumulated: 0,
      base: rotateAngle,
      centerX,
      centerY,
      lastAngle: pointerAngle(event.clientX, event.clientY, centerX, centerY),
    };
    setDraggingRotate(true);
    setFeedback('idle');
  };

  const moveRotate = (event: ReactPointerEvent<HTMLDivElement>) => {
    const drag = rotateDrag.current;
    if (!drag || (captchaRequired && !captcha)) return;
    const angle = pointerAngle(event.clientX, event.clientY, drag.centerX, drag.centerY);
    const delta = normalizeAngleDelta(angle - drag.lastAngle);
    drag.lastAngle = angle;
    drag.accumulated += delta;
    setRotateAngle(drag.base + drag.accumulated);
  };

  const endRotate = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
    const drag = rotateDrag.current;
    if (!drag) {
      resetRotate();
      return;
    }
    // The up position may travel a bit past the last move; fold it in before committing.
    const angle = pointerAngle(event.clientX, event.clientY, drag.centerX, drag.centerY);
    const finalAngle = drag.base + drag.accumulated + normalizeAngleDelta(angle - drag.lastAngle);
    setDraggingRotate(false);
    rotateDrag.current = null;
    commitRotate(finalAngle);
  };

  const cancelRotate = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
    resetRotate();
    setFeedback('idle');
  };

  const handleRotateKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (captchaLoading || locked || loading || submittingRef.current
      || feedback === 'verifying' || feedback === 'success' || feedback === 'error' || (captchaRequired && !captcha)) return;
    if (captchaRequired && (expired || isExpired())) {
      markExpired();
      return;
    }
    const step = event.shiftKey ? ROTATE_KEYBOARD_BIG_STEP : ROTATE_KEYBOARD_STEP;
    let next = rotateAngle;
    if (event.key === 'ArrowRight' || event.key === 'ArrowUp') next += step;
    else if (event.key === 'ArrowLeft' || event.key === 'ArrowDown') next -= step;
    else if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      commitRotate(rotateAngle);
      return;
    } else return;
    event.preventDefault();
    setFeedback('idle');
    setRotateAngle(next);
  };

  // React registers wheel listeners as passive at the root, so fine-tuning the
  // angle with the wheel needs a non-passive native listener to stop the page
  // scrolling behind the modal. Route through a ref to always see fresh state.
  const handleRotateWheel = (event: WheelEvent) => {
    event.preventDefault();
    if (captchaLoading || locked || loading || submittingRef.current
      || feedback === 'verifying' || feedback === 'success' || feedback === 'error' || (captchaRequired && !captcha)) return;
    if (captchaRequired && (expired || isExpired())) {
      markExpired();
      return;
    }
    setFeedback('idle');
    setRotateAngle((current) => current + (event.deltaY > 0 ? ROTATE_WHEEL_STEP : -ROTATE_WHEEL_STEP));
  };
  const rotateWheelRef = useRef(handleRotateWheel);
  rotateWheelRef.current = handleRotateWheel;

  useEffect(() => {
    const stage = rotateStageRef.current;
    if (!stage || captcha?.captchaType !== 'rotate') return;
    const onWheel = (event: WheelEvent) => rotateWheelRef.current(event);
    stage.addEventListener('wheel', onWheel, { passive: false });
    return () => stage.removeEventListener('wheel', onWheel);
  }, [captcha]);

  const handleSlideKeyDown = (event: ReactKeyboardEvent<HTMLButtonElement>) => {
    if (captchaLoading || locked || loading || submittingRef.current || feedback === 'success' || (captchaRequired && !captcha)) return;
    if (captchaRequired && (expired || isExpired())) {
      markExpired();
      return;
    }
    const step = event.shiftKey ? SLIDE_KEYBOARD_BIG_STEP : SLIDE_KEYBOARD_STEP;
    let next = slideX;
    if (event.key === 'ArrowRight') next += step;
    else if (event.key === 'ArrowLeft') next -= step;
    else if (event.key === 'Home') next = 0;
    else if (event.key === 'End') next = slideMax;
    else if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      commitSlide(slideX);
      return;
    } else return;
    event.preventDefault();
    setFeedback('idle');
    setSlideX(clamp(next, 0, slideMax));
  };

  const handleClickStage = (event: ReactMouseEvent<HTMLDivElement>) => {
    if (!captcha || captcha.captchaType !== 'click') return;
    if (captchaLoading || locked || loading || submittingRef.current || feedback === 'verifying' || feedback === 'success') return;
    if (expired || isExpired()) {
      markExpired();
      return;
    }
    const rect = event.currentTarget.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    // Clicking an existing marker removes it; remaining markers renumber
    // automatically because their labels follow array order.
    const hitIndex = findClickPointIndex(clickPoints, event.clientX, event.clientY, rect, captcha.width, captcha.height);
    if (hitIndex >= 0) {
      // Undoing a pick also cancels a pending auto-submit so the user can fix
      // a mis-tap during the 1s beat after the last character.
      clearClickAutoSubmit();
      setClickPoints((current) => current.filter((_, index) => index !== hitIndex));
      setHoverPointIndex(null);
      setFeedback('idle');
      return;
    }
    if (clickPoints.length >= captcha.challengeLen) return;
    const x = Math.round(((event.clientX - rect.left) / rect.width) * captcha.width);
    const y = Math.round(((event.clientY - rect.top) / rect.height) * captcha.height);
    const nextCount = clickPoints.length + 1;
    setClickPoints((current) => [...current, { x, y }]);
    setFeedback('idle');
    if (captcha.challengeLen > 0 && nextCount >= captcha.challengeLen) {
      clearClickAutoSubmit();
      clickAutoSubmitTimerRef.current = window.setTimeout(() => {
        clickAutoSubmitTimerRef.current = null;
        confirmChallengeRef.current();
      }, CLICK_AUTO_SUBMIT_DELAY_MS);
    }
  };

  const handleClickStageHover = (event: ReactMouseEvent<HTMLDivElement>) => {
    if (!captcha || captcha.captchaType !== 'click') return;
    const interactive = clickPoints.length > 0
      && !(captchaLoading || locked || loading || submittingRef.current
        || feedback === 'verifying' || feedback === 'success' || expired);
    if (!interactive) {
      if (hoverPointIndex !== null) setHoverPointIndex(null);
      return;
    }
    const rect = event.currentTarget.getBoundingClientRect();
    const hitIndex = findClickPointIndex(clickPoints, event.clientX, event.clientY, rect, captcha.width, captcha.height);
    const nextHover = hitIndex >= 0 ? hitIndex : null;
    if (nextHover !== hoverPointIndex) setHoverPointIndex(nextHover);
  };

  const confirmChallenge = () => {
    clearClickAutoSubmit();
    if (submittingRef.current || captchaLoading || locked || loading || feedback === 'success') return;
    if (!buildCaptchaCode()) return;
    if (captchaRequired && (expired || isExpired())) {
      markExpired();
      return;
    }
    committingRef.current = true;
    setFeedback('verifying');
    const finish = () => {
      committingRef.current = false;
    };
    const pending = credentialsRef.current;
    if (pending) {
      void submit(pending).finally(finish);
      return;
    }
    void form.validateFields()
      .then((values) => submit(values as { password: string; username: string }))
      .catch((error: { errorFields?: { errors: string[] }[] }) => {
        showFieldErrorsAtTop(error.errorFields);
        setFeedback('idle');
      })
      .finally(finish);
  };
  // The auto-submit timer runs from the render that placed the last point, so
  // route it through a ref to always call the latest closure.
  confirmChallengeRef.current = confirmChallenge;

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      if (successTimerRef.current !== null) window.clearTimeout(successTimerRef.current);
      if (errorRefreshTimerRef.current !== null) window.clearTimeout(errorRefreshTimerRef.current);
      if (shakeTimerRef.current !== null) window.clearTimeout(shakeTimerRef.current);
      if (clickAutoSubmitTimerRef.current !== null) window.clearTimeout(clickAutoSubmitTimerRef.current);
    };
  }, []);

  useEffect(() => {
    let cancelled = false;
    void getTenantContextApi()
      .then((result) => {
        if (!cancelled && result.resolved && result.name) setTenantName(result.name);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    const element = trackRef.current;
    if (!element || typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(() => forceScaleRefresh((value) => value + 1));
    observer.observe(element);
    return () => observer.disconnect();
  }, [modalOpen]);

  // Hand focus to the freshly revealed challenge so keyboard users can finish
  // it without tabbing through the form again.
  useEffect(() => {
    if (!focusPendingRef.current || !modalOpen || !captcha) return;
    focusPendingRef.current = false;
    // The modal portal mounts after this render, so focus after the next frame.
    const frame = window.requestAnimationFrame(() => {
      // Slide finishes on its grip, rotate on the stage itself (direct drag);
      // click auto-submits once the last character is picked, so there is no
      // control to focus.
      if (captcha.captchaType === 'rotate') rotateStageRef.current?.focus();
      else if (captcha.captchaType === 'slide') handleRef.current?.focus();
    });
    return () => window.cancelAnimationFrame(frame);
  }, [captcha, modalOpen]);

  useEffect(() => {
    const saved = localStorage.getItem(REMEMBER_ME_KEY) || '';
    if (saved) {
      form.setFieldValue('username', saved);
      setRemember(true);
    }
    // Only learn whether this deployment requires a captcha. The puzzle itself is
    // fetched lazily when the user presses "Start verification", so the page opens clean.
    void loadChallenge(saved);
  }, [form, loadChallenge]);

  // 登录验证码样式可能在其它标签页或设备上被修改（例如切换为「关闭验证」）。
  // 定时并回到页面时重新读取公开挑战参数，使验证码窗口与登录入口实时同步。
  useEffect(() => {
    const syncChallenge = () => {
      if (document.visibilityState !== 'visible') return;
      const username = (form.getFieldValue('username') as string | undefined) ?? '';
      void loadChallenge(username, { silent: true });
    };
    const timer = window.setInterval(syncChallenge, CHALLENGE_POLL_MS);
    window.addEventListener('focus', syncChallenge);
    document.addEventListener('visibilitychange', syncChallenge);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener('focus', syncChallenge);
      document.removeEventListener('visibilitychange', syncChallenge);
    };
  }, [form, loadChallenge]);

  // 验证码签发失败（例如刚好切换为「关闭验证」被后端拒绝）时立即重读策略，
  // 不等下一次轮询就收起窗口并切换登录控件。
  useEffect(() => {
    if (challengeSyncTick === 0) return;
    const username = (form.getFieldValue('username') as string | undefined) ?? '';
    void loadChallenge(username, { silent: true });
  }, [challengeSyncTick, form, loadChallenge]);

  useEffect(() => {
    if (configuredAccountLockMs <= 0) return;
    if (lockUntil === null || lockUntil <= Date.now() || !lockedUsername) return;
    setLockTotalMs(configuredAccountLockMs);
    writePersistedLoginLock({
      lockUntil,
      lockTotalMs: configuredAccountLockMs,
      lockedUsername,
    });
  }, [configuredAccountLockMs, lockUntil, lockedUsername]);

  useEffect(() => {
    let cancelled = false;
    void getSignupStatus()
      .then((status) => {
        if (!cancelled) setSignupEnabled(status.enabled);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    void publicAuthProvidersApi()
      .then((items) => {
        // Only one config per provider type can be enabled, but guard against
        // stale/legacy data by keeping the first entry for each type so the
        // login page never shows two identical vendor buttons.
        const seen = new Set<string>();
        return items
          .filter(
            (item): item is OAuthProvider =>
              typeof item.id === 'number' &&
              typeof item.providerType === 'string' &&
              item.providerType !== '',
          )
          .map((item) => ({ id: item.id, providerType: item.providerType }))
          .filter((item) => {
            const key = item.providerType;
            if (seen.has(key)) return false;
            seen.add(key);
            return true;
          });
      })
      .then((list) => setProviders(list))
      .catch(() => setProviders([]));
  }, []);

  // One tick per second is enough: the bar itself is animated by the CSS
  // `transition: transform 1s linear` on `.auth-login-lock-progress`, so a
  // 250ms JS tick only forced the interval to be torn down and rebuilt four
  // times a second and re-rendered the whole login form for nothing.
  // Re-sync on visibilitychange because background tabs throttle timers.
  useEffect(() => {
    if (lockUntil === null) return;
    const tick = () => setNow(Date.now());
    tick();
    const timer = window.setInterval(tick, 1000);
    const onVisible = () => {
      if (!document.hidden) tick();
    };
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisible);
    };
  }, [lockUntil]);

  useEffect(() => {
    if (lockUntil === null || lockUntil > now) return;
    setLockUntil(null);
    setLockTotalMs(null);
    setLockedUsername(null);
    writePersistedLoginLock(null);
    setFeedback('idle');
    if (errorRefreshPendingRef.current) {
      errorRefreshPendingRef.current = false;
      if (modalOpen && captchaRequired) void refreshCaptcha(true);
      return;
    }
    if (verifying && !captcha) void refreshCaptcha();
  }, [captcha, captchaRequired, modalOpen, verifying, lockUntil, now, refreshCaptcha]);

  // Flip to the expired mask the moment the puzzle's TTL elapses, without
  // waiting for the user to touch the slider.
  useEffect(() => {
    if (!captcha || captchaExpiresAt <= 0) return;
    const delay = captchaExpiresAt - Date.now();
    if (delay <= 0) {
      setExpired(true);
      return;
    }
    const timer = window.setTimeout(() => setExpired(true), delay);
    return () => window.clearTimeout(timer);
  }, [captcha, captchaExpiresAt]);

  useEffect(() => {
    if (feedback !== 'error') return;
    // When a failed answer waits for the lock/cool-down countdown before
    // refreshing, keep the failure copy up for the whole countdown; the
    // countdown-end effect resets it together with the fresh puzzle.
    if (errorRefreshPendingRef.current) return;
    const timer = window.setTimeout(() => setFeedback('idle'), 1200);
    return () => window.clearTimeout(timer);
  }, [feedback]);

  // The catalog label key drives the accessible/hover label (GitHub / 微信扫码 …),
  // matching the binding cards; the button itself shows only the provider icon.
  const providerLabel = (providerType: string) => {
    const key = PROVIDER_TYPE_LABEL_KEYS[providerType];
    return key ? t(key) : providerType;
  };

  const startOAuth = async (provider: OAuthProvider) => {
    setStartingId(provider.id);
    try {
      const result = await startOAuthApi(provider.id);
      window.location.assign(result.authorizationUrl);
    } finally {
      setStartingId(undefined);
    }
  };

  const feedbackMessage = feedback === 'verifying'
    ? t('auth.captchaVerifying')
    : feedback === 'error' ? t('auth.captchaFailed') : '';
  // The track itself is the login button when captcha is off. Dimming only the
  // handle leaves the rest of the button looking live, so mark the whole track.
  const slideDisabled = (captchaRequired && !captcha) || captchaLoading || locked
    || loading || submittingRef.current || feedback === 'verifying' || feedback === 'success'
    || feedback === 'error' || expired;

  const rotateAngleDisplay = normalizeAngle360(rotateAngle);
  const statusOverlay = feedback === 'verifying' || feedback === 'success' ? (
    <div className={`auth-slide-captcha-status is-${feedback}`} role="status">
      {feedback === 'success'
        ? <CheckCircle2 size={30} strokeWidth={2} />
        : <Loader2 className="auth-slide-captcha-status-spin" size={30} strokeWidth={2} />}
      <span>{feedback === 'success' ? t('auth.verifyPassed') : t('auth.captchaVerifying')}</span>
    </div>
  ) : null;
  const closeAllowed = feedback !== 'verifying' && feedback !== 'success';
  const refreshDisabled = captchaLoading || locked || !closeAllowed;
  const captchaKindLabel = captcha?.captchaType === 'click'
    ? t('auth.captchaKindClick')
    : captcha?.captchaType === 'rotate'
      ? t('auth.captchaKindRotate')
      : t('auth.captchaKindSlide');

  const challengeBoard = !captcha ? (
    <div className="auth-slide-captcha-loading">{t('auth.captchaLoading')}</div>
  ) : captcha.captchaType === 'click' ? (
    <div className="auth-click-captcha">
      <div className="auth-click-captcha-instruction">
        <img alt="" className="auth-click-captcha-thumb" draggable={false} src={captcha.pieceBase64} />
        <span>{t('auth.captchaClickHint')}</span>
      </div>
      <div
        className={`auth-click-captcha-stage${hoverPointIndex !== null ? ' is-removable-hover' : ''}`}
        style={{ aspectRatio: `${captcha.width} / ${captcha.height}` }}
        onClick={handleClickStage}
        onMouseLeave={() => setHoverPointIndex(null)}
        onMouseMove={handleClickStageHover}
      >
        <img alt={t('auth.captcha')} className="auth-slide-captcha-bg" draggable={false} src={captcha.imageBase64} />
        {clickPoints.map((point, index) => (
          <span
            className={`auth-click-captcha-marker${hoverPointIndex === index ? ' is-removable' : ''}`}
            key={`${point.x}-${point.y}-${index}`}
            style={{
              left: `${(point.x / captcha.width) * 100}%`,
              top: `${(point.y / captcha.height) * 100}%`,
            }}
          >
            {index + 1}
          </span>
        ))}
        {statusOverlay}
      </div>
      {feedback === 'error' ? (
        <span className="auth-click-captcha-hint is-error" role="alert">{t('auth.captchaFailed')}</span>
      ) : null}
    </div>
  ) : captcha.captchaType === 'rotate' ? (
    <div className="auth-rotate-captcha">
      <div
        aria-label={t('auth.captchaRotateDragHint')}
        aria-valuemax={360}
        aria-valuemin={0}
        aria-valuenow={rotateAngleDisplay}
        className={`auth-rotate-captcha-stage${draggingRotate ? ' is-dragging' : ''}${slideDisabled ? ' is-disabled' : ''}`}
        ref={rotateStageRef}
        role="slider"
        tabIndex={0}
        onKeyDown={handleRotateKeyDown}
        onPointerCancel={cancelRotate}
        onPointerDown={beginRotate}
        onPointerMove={moveRotate}
        onPointerUp={endRotate}
      >
        <img alt={t('auth.captcha')} className="auth-slide-captcha-bg" draggable={false} src={captcha.imageBase64} />
        <img
          alt=""
          className="auth-rotate-captcha-thumb"
          draggable={false}
          src={captcha.pieceBase64}
          style={{ transform: `rotate(${rotateAngle}deg)` }}
        />
        {statusOverlay}
      </div>
      <span className={`auth-rotate-captcha-hint${feedback === 'error' ? ' is-error' : ''}`}>
        {feedback === 'error' ? t('auth.captchaFailed') : t('auth.captchaRotateDragHint')}
      </span>
    </div>
  ) : (
    <div className="auth-slide-captcha-stage" style={{ aspectRatio: `${captcha.width} / ${captcha.height}` }}>
      <img alt={t('auth.captcha')} className="auth-slide-captcha-bg" draggable={false} src={captcha.imageBase64} />
      <img
        alt=""
        className="auth-slide-captcha-piece"
        draggable={false}
        src={captcha.pieceBase64}
        style={{
          left: slideX * scale,
          top: captcha.pieceTop * scale,
          width: captcha.pieceSize * scale,
          height: captcha.pieceSize * scale,
        }}
      />
      {statusOverlay}
    </div>
  );

  const slideCaptcha = (
    <div className={`auth-slide-captcha is-${feedback}${captchaRequired ? ' is-captcha' : ''}`}>
      <div className="auth-slide-captcha-board">
        {captchaRequired && challengeBoard}
        {!captchaRequired || captcha?.captchaType === 'slide' ? (
          <AuthLoginActionSurface>
            <div
              className={`auth-slide-captcha-track${slideDisabled ? ' is-disabled' : ''}${showLockCountdown && !captchaRequired ? ' is-locked' : ''}`}
              ref={trackRef}
              style={showLockCountdown && !captchaRequired ? lockSurfaceStyle : undefined}
            >
              <div className="auth-slide-captcha-fill" style={{ width: slideX * scale + handleWidth / 2 }} />
              <span className={`auth-slide-captcha-hint${feedback === 'error' ? ' is-error' : ''}${feedback === 'idle' && !expired && !showLockCountdown ? ' is-shimmer' : ''}`}>
                {captchaRequired
                  ? (feedback === 'error'
                    ? t('auth.captchaFailed')
                    : t('auth.captchaPlaceholder'))
                  : t('auth.slideToLogin')}
              </span>
              {showLockCountdown && !captchaRequired ? (
                <>
                  <div className="auth-lock-bar">
                    <Lock aria-hidden size={13} strokeWidth={2.4} />
                    <span className="auth-lock-bar-text" data-testid="login-lock-countdown">
                      <LockCountdownText remaining={lockRemaining} />
                    </span>
                  </div>
                  <LoginLockProgressBar remaining={lockRemaining} totalMs={lockTotalMs} />
                </>
              ) : null}
              <button
                ref={handleRef}
                aria-label={captchaRequired ? t('auth.captcha') : t('auth.slideToLogin')}
                aria-valuemax={slideMax}
                aria-valuemin={0}
                aria-valuenow={Math.round(slideX)}
                className={`auth-slide-captcha-handle${slideX === 0 ? ' is-at-start' : ''}${draggingSlide ? ' is-dragging' : ''}${loading ? ' is-busy' : ''}`}
                disabled={slideDisabled}
                role="slider"
                style={{ left: slideX * scale, width: handleWidth }}
                tabIndex={0}
                type="button"
                onKeyDown={handleSlideKeyDown}
                onPointerCancel={cancelSlide}
                onPointerDown={beginSlide}
                onPointerMove={moveSlide}
                onPointerUp={endSlide}
              >
                {loading
                  ? <Loader2 className="auth-slide-captcha-status-spin" size={16} />
                  : <ArrowRight size={18} strokeWidth={2.6} />}
              </button>
            </div>
          </AuthLoginActionSurface>
        ) : null}
        {captchaRequired && captcha && expired ? (
          <button
            aria-label={t('auth.captchaExpired')}
            className="auth-slide-captcha-expired"
            onClick={() => void refreshCaptcha(true)}
            title={t('auth.captchaExpired')}
            type="button"
          >
            <RefreshCw size={30} strokeWidth={1.8} />
            <span className="auth-slide-captcha-expired-title">{t('auth.captchaExpiredTitle')}</span>
            <span className="auth-slide-captcha-expired-hint">{t('auth.captchaExpiredHint')}</span>
          </button>
        ) : null}
      </div>
      <span aria-live="polite" className="auth-slide-captcha-sr">{feedbackMessage}</span>
    </div>
  );

  return (
    <div className="auth-form-card">
      <AuthTitle subtitle={t('auth.loginSubtitle')} title={t('auth.loginTitle')} />
      {tenantName ? (
        <Alert showIcon style={{ marginBottom: 16 }} title={t('auth.tenantBanner', { name: tenantName })} type="info" />
      ) : null}
      <Form
        className="auth-login-form"
        form={form}
        layout="vertical"
        onFinish={(values) => handleFormSubmit(values as { password: string; username: string })}
        onFinishFailed={({ errorFields }) => showFieldErrorsAtTop(errorFields)}
        requiredMark={false}
      >
        <Form.Item
          className={shakeFields.username ? 'is-shake-error' : undefined}
          getValueFromEvent={asciiCredentialFromInput}
          name="username"
          rules={[
            { required: true, message: t('auth.usernameRequired') },
            { validator: formValidator(asciiCredentialError) },
          ]}
        >
          <Input autoComplete="username" placeholder={t('auth.usernamePlaceholder')} size="large" />
        </Form.Item>
        <Form.Item
          className={shakeFields.password ? 'is-shake-error' : undefined}
          getValueFromEvent={asciiCredentialFromInput}
          name="password"
          rules={[
            { required: true, message: t('auth.passwordRequired') },
            { validator: formValidator(asciiCredentialError) },
          ]}
        >
          <Input.Password autoComplete="current-password" placeholder={t('auth.passwordPlaceholder')} size="large" />
        </Form.Item>
        <div className="auth-remember-row">
          <Checkbox checked={remember} onChange={(event) => setRemember(event.target.checked)}>
            {t('auth.rememberMe')}
          </Checkbox>
          {passwordResetChannel && !verifying ? (
            <Link className="auth-forgot-password-link" to="/auth/forgot-password">{t('auth.forgotPassword')}</Link>
          ) : null}
        </div>
        <div className="auth-login-action">
          {!captchaRequired ? slideCaptcha : null}
          {captchaRequired ? (
            <AuthLoginActionSurface>
              <Button
                block
                className={`auth-login-submit${showLockCountdown ? ' is-locked' : ''}`}
                data-testid="login-submit"
                disabled={locked}
                style={showLockCountdown ? lockSurfaceStyle : undefined}
                htmlType="button"
                loading={captchaLoading || loading}
                onClick={handleSubmitClick}
                size="large"
                type="primary"
              >
                <span className="auth-login-submit-inner">
                  {showLockCountdown ? (
                    <>
                      <Lock aria-hidden size={14} strokeWidth={2.4} />
                      <span className="auth-login-lock-text" data-testid="login-lock-countdown">
                        <LockCountdownText remaining={lockRemaining} />
                      </span>
                    </>
                  ) : (
                    <span>{t('login')}</span>
                  )}
                </span>
                {showLockCountdown ? (
                  <LoginLockProgressBar remaining={lockRemaining} totalMs={lockTotalMs} />
                ) : null}
              </Button>
            </AuthLoginActionSurface>
          ) : null}
        </div>
      </Form>
      {providers.length > 0 && !verifying ? (
        <div className="auth-oauth-block">
          <Divider plain>{t('auth.oauthDivider')}</Divider>
          <div className="auth-oauth-list">
            {providers.map((provider) => {
              const label = providerLabel(provider.providerType);
              return (
                <Tooltip key={provider.id} title={label}>
                  <Button
                    aria-label={label}
                    className="auth-oauth-provider"
                    loading={startingId === provider.id}
                    onClick={() => void startOAuth(provider)}
                  >
                    <SocialProviderIcon className="auth-oauth-provider-icon" providerType={provider.providerType} />
                  </Button>
                </Tooltip>
              );
            })}
          </div>
        </div>
      ) : null}
      {signupEnabled && !verifying ? (
        <div className="auth-links">
          <span>{t('signup.noAccount')}</span>
          <Link to="/auth/register">{t('signup.submit')}</Link>
        </div>
      ) : null}
      {modalOpen ? (
        <Modal
          className="auth-captcha-modal"
          rootClassName={`auth-captcha-root auth-captcha-root--${panelSide}`}
          open
          centered
          closable={false}
          footer={null}
          width={360}
          mask={{ closable: closeAllowed }}
          onCancel={closeCaptchaModal}
        >
          <div className="auth-captcha-shell">
            <header className="auth-captcha-head">
              <span className="auth-captcha-head-icon" aria-hidden>
                <ShieldCheck size={18} strokeWidth={2} />
              </span>
              <div className="auth-captcha-head-text">
                <div className="auth-captcha-head-title">
                  {t('auth.captchaTitle')}
                  <span className="auth-captcha-kind">{captchaKindLabel}</span>
                </div>
                <span className="auth-captcha-head-sub">{t('auth.captchaSubtitle')}</span>
              </div>
              <div className="auth-captcha-head-actions">
                <button
                  aria-label={t('auth.captchaRefreshLabel')}
                  className="auth-captcha-icon-btn"
                  disabled={refreshDisabled}
                  title={t('auth.captchaRefreshLabel')}
                  type="button"
                  onClick={() => void refreshCaptcha()}
                >
                  <RefreshCw size={15} strokeWidth={2.2} />
                </button>
                <button
                  aria-label={t('auth.captchaClose')}
                  className="auth-captcha-icon-btn"
                  disabled={!closeAllowed}
                  title={t('auth.captchaClose')}
                  type="button"
                  onClick={closeCaptchaModal}
                >
                  <X size={16} strokeWidth={2.2} />
                </button>
              </div>
            </header>
            <div className="auth-captcha-body">{slideCaptcha}</div>
          </div>
        </Modal>
      ) : null}
    </div>
  );
}


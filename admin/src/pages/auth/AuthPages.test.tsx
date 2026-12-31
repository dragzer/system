import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { ACCOUNT_LOCK_DURATION_MS, REMEMBER_ME_KEY } from '@/constants/auth';
import { LoginPage, loginLockAccentFromRatio, loginLockProgressScale, resolveLockTotalMs } from './AuthPages';

const mocks = vi.hoisted(() => ({
  loginChallengeApi: vi.fn(),
  issueCaptchaApi: vi.fn(),
  publicAuthProvidersApi: vi.fn(),
  getTenantContextApi: vi.fn(),
  login: vi.fn(),
  navigate: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
  clear: vi.fn(),
}));

vi.mock('@/api/auth', () => ({
  exchangeOAuthApi: vi.fn(),
  getTenantContextApi: mocks.getTenantContextApi,
  issueCaptchaApi: mocks.issueCaptchaApi,
  loginChallengeApi: mocks.loginChallengeApi,
  publicAuthProvidersApi: mocks.publicAuthProvidersApi,
  startOAuthApi: vi.fn(),
}));

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ login: mocks.login, loading: false }),
}));

vi.mock('@/stores/access', () => ({
  useAccessStore: { getState: () => ({ userInfo: { homePath: '/analytics', nickname: '管理员' } }) },
}));

vi.mock('@/components/auth/AuthToast', () => ({
  AUTH_TOAST_HOLD_MS: 3000,
  authToast: { error: mocks.error, success: mocks.success, clear: mocks.clear },
  AuthLoginActionSurface: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  AuthToastHost: () => null,
  AuthToastView: ({ text }: { text: string }) => <div data-testid="auth-toast-view">{text}</div>,
}));

vi.mock('@/layout/AuthLayout', () => ({
  AuthLayout: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  AuthTitle: () => <div />,
}));

vi.mock('react-router-dom', () => ({
  Link: ({ to, children, className }: { to: string; children?: React.ReactNode; className?: string }) => (
    <a className={className} href={to}>{children}</a>
  ),
  useLocation: () => ({ search: '' }),
  useNavigate: () => mocks.navigate,
}));

function captchaResult(expiresIn = 300) {
  return {
    captchaId: 'captcha-1',
    captchaType: 'slide' as const,
    imageBase64: 'data:image/svg+xml;base64,AAAA',
    pieceBase64: 'data:image/svg+xml;base64,BBBB',
    width: 300,
    height: 150,
    pieceSize: 60,
    pieceTop: 46,
    expiresIn,
  };
}

function clickCaptchaResult() {
  return {
    ...captchaResult(),
    captchaType: 'click' as const,
    pieceSize: 0,
    pieceTop: 0,
    challengeLen: 2,
  };
}

function rotateCaptchaResult() {
  return {
    ...captchaResult(),
    captchaType: 'rotate' as const,
    width: 220,
    height: 220,
    pieceSize: 0,
    pieceTop: 0,
  };
}

async function fillCredentials() {
  fireEvent.change(screen.getByPlaceholderText('用户名'), { target: { value: 'admin' } });
  fireEvent.change(screen.getByPlaceholderText('密码'), { target: { value: 'pass1234' } });
}

// When captcha is enabled the page shows a Login button; pressing it validates
// the form, issues the puzzle and opens the modal.
async function renderLogin() {
  render(<LoginPage />);
  await fillCredentials();
  fireEvent.click(await screen.findByRole('button', { name: /登\s*录/ }));
  await waitFor(() => expect(mocks.issueCaptchaApi).toHaveBeenCalled());
}

function drag(handle: HTMLElement, from: number, to: number) {
  fireEvent.pointerDown(handle, { clientX: from, pointerId: 1 });
  fireEvent.pointerMove(handle, { clientX: to, pointerId: 1 });
  fireEvent.pointerUp(handle, { clientX: to, pointerId: 1 });
}

describe('LoginPage 滑块验证', () => {
  beforeAll(() => {
    Object.defineProperty(Element.prototype, 'setPointerCapture', { configurable: true, value: vi.fn() });
    Object.defineProperty(Element.prototype, 'releasePointerCapture', { configurable: true, value: vi.fn() });
    Object.defineProperty(Element.prototype, 'hasPointerCapture', { configurable: true, value: () => false });
  });

  beforeEach(() => {
    window.localStorage.clear();
    window.sessionStorage.clear();
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: true, lockMinutes: 30 });
    mocks.issueCaptchaApi.mockImplementation(() => Promise.resolve(captchaResult()));
    mocks.publicAuthProvidersApi.mockResolvedValue([]);
    mocks.getTenantContextApi.mockResolvedValue({ resolved: false, tenantId: 0, slug: '', name: '' });
    mocks.login.mockResolvedValue('/analytics');
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
    vi.restoreAllMocks();
  });

  it('挂载时只查询挑战；点「登录」后才签发滑块拼图', async () => {
    render(<LoginPage />);
    await waitFor(() => expect(mocks.loginChallengeApi).toHaveBeenCalledTimes(1));
    expect(mocks.issueCaptchaApi).not.toHaveBeenCalled();
    expect(await screen.findByRole('button', { name: /登\s*录/ })).toBeInTheDocument();
    expect(screen.queryByAltText('滑块验证')).not.toBeInTheDocument();

    await fillCredentials();
    fireEvent.click(screen.getByRole('button', { name: /登\s*录/ }));

    await waitFor(() => expect(mocks.issueCaptchaApi).toHaveBeenCalledTimes(1));
    expect(screen.getByAltText('滑块验证')).toBeInTheDocument();
    expect(screen.getByRole('slider')).toHaveAttribute('aria-valuemin', '0');
    expect(mocks.login).not.toHaveBeenCalled();
  });

  it('点「登录」弹出模态框,不提交登录,表单仍在', async () => {
    await renderLogin();
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(screen.getByRole('slider')).toBeInTheDocument();
    expect(screen.getByPlaceholderText('密码')).toBeInTheDocument();
    expect(screen.getByText('安全验证')).toBeInTheDocument();
    expect(screen.queryByText('Dragz 安全验证')).not.toBeInTheDocument();
    expect(document.querySelector('.auth-slide-captcha-handle svg')).toBeInTheDocument();
    expect(document.querySelector('.auth-slide-captcha-hint')).toHaveClass('is-shimmer');
    expect(mocks.login).not.toHaveBeenCalled();
  });

  it('密码错误时关闭模态框退回表单并 toast 提示', async () => {
    mocks.login.mockRejectedValueOnce({
      response: { data: { code: 40101, message: '用户名或密码错误' } },
    });
    await renderLogin();
    drag(screen.getByRole('slider'), 0, 60);
    await waitFor(() => expect(mocks.error).toHaveBeenCalledWith('用户名或密码错误'));
    await waitFor(() => expect(screen.queryByRole('slider')).not.toBeInTheDocument());
    expect(screen.getByPlaceholderText('密码')).toHaveValue('pass1234');
  });

  it('网络错误不伪装成锁定倒计时，也不写入会话锁定状态', async () => {
    // No HTTP envelope at all: offline, gateway timeout, or a 5xx page.
    mocks.login.mockRejectedValueOnce(new Error('Network Error'));
    await renderLogin();
    drag(screen.getByRole('slider'), 0, 60);
    await waitFor(() => expect(mocks.error).toHaveBeenCalled());
    expect(screen.queryByTestId('login-lock-countdown')).not.toBeInTheDocument();
    expect(document.querySelector('.auth-login-lock-progress')).toBeNull();
    expect(await screen.findByTestId('login-submit')).not.toBeDisabled();
    expect(window.sessionStorage.getItem(`LOGIN_LOCK_STATE_${location.hostname}`)).toBeNull();
  });

  it('验证码验证失败时图片下方内联显示失败,延时换新图', async () => {
    mocks.login.mockRejectedValueOnce({
      response: {
        data: {
          code: 40002,
          message: '滑块验证失败，请刷新验证码后重试',
          data: { captchaRequired: true, captchaError: 'invalid' },
        },
      },
    });
    await renderLogin();
    drag(screen.getByRole('slider'), 0, 60);
    await waitFor(() => expect(document.querySelector('.auth-slide-captcha-hint.is-error')).toHaveTextContent('验证未通过，请重试'));
    expect(mocks.error).not.toHaveBeenCalled();
    expect(mocks.issueCaptchaApi).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(mocks.issueCaptchaApi).toHaveBeenCalledTimes(2), { timeout: 3000 });
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(screen.getByRole('slider')).toBeInTheDocument();
    expect(window.localStorage.getItem(REMEMBER_ME_KEY)).toBeNull();
  });

  it('服务端判定失效时遮住图片与滑块,不弹提示,点击遮罩刷新', async () => {
    mocks.login.mockRejectedValueOnce({
      response: {
        data: {
          code: 40002,
          message: '验证码已失效，请刷新验证码后重试',
          data: { captchaRequired: true, captchaError: 'expired' },
        },
      },
    });
    await renderLogin();
    drag(screen.getByRole('slider'), 0, 60);
    const mask = await screen.findByRole('button', { name: '验证码已失效，点击刷新' });
    expect(mocks.error).not.toHaveBeenCalled();
    expect(mocks.issueCaptchaApi).toHaveBeenCalledTimes(1);
    fireEvent.click(mask);
    await waitFor(() => expect(mocks.issueCaptchaApi).toHaveBeenCalledTimes(2));
    expect(screen.queryByRole('button', { name: '验证码已失效，点击刷新' })).not.toBeInTheDocument();
  });

  it('未提交验证码时提示完成验证', async () => {
    mocks.login.mockRejectedValueOnce({
      response: {
        data: {
          code: 40002,
          message: '请完成滑块验证',
          data: { captchaRequired: true, captchaError: 'required' },
        },
      },
    });
    await renderLogin();
    drag(screen.getByRole('slider'), 0, 60);
    await waitFor(() => expect(mocks.issueCaptchaApi).toHaveBeenCalledTimes(2));
    expect(mocks.error).toHaveBeenCalledWith('请完成滑块验证');
  });

  it('用户名与密码输入会过滤中文等非 ASCII 字符', async () => {
    render(<LoginPage />);
    const username = screen.getByPlaceholderText('用户名');
    const password = screen.getByPlaceholderText('密码');
    fireEvent.change(username, { target: { value: 'admin用户' } });
    fireEvent.change(password, { target: { value: 'pass密码123' } });
    await waitFor(() => expect(username).toHaveValue('admin'));
    expect(password).toHaveValue('pass123');
  });

  it('验证码模式下点「登录」且用户名为空则聚焦用户名且不弹 toast', async () => {
    render(<LoginPage />);
    fireEvent.click(await screen.findByRole('button', { name: /登\s*录/ }));
    const username = screen.getByPlaceholderText('用户名');
    await waitFor(() => expect(document.activeElement).toBe(username));
    expect(username.closest('.ant-form-item')).toHaveClass('is-shake-error');
    expect(mocks.error).not.toHaveBeenCalled();
    expect(mocks.issueCaptchaApi).not.toHaveBeenCalled();
  });

  it('验证码模式下点「登录」且密码为空则聚焦密码且不弹 toast', async () => {
    render(<LoginPage />);
    fireEvent.change(screen.getByPlaceholderText('用户名'), { target: { value: 'admin' } });
    fireEvent.click(await screen.findByRole('button', { name: /登\s*录/ }));
    const password = screen.getByPlaceholderText('密码');
    await waitFor(() => expect(document.activeElement).toBe(password));
    expect(password.closest('.ant-form-item')).toHaveClass('is-shake-error');
    expect(mocks.error).not.toHaveBeenCalled();
    expect(mocks.issueCaptchaApi).not.toHaveBeenCalled();
  });

  it('验证码模式下点「登录」且用户名与密码均为空则两项均抖动', async () => {
    render(<LoginPage />);
    fireEvent.click(await screen.findByRole('button', { name: /登\s*录/ }));
    const username = screen.getByPlaceholderText('用户名');
    const password = screen.getByPlaceholderText('密码');
    await waitFor(() => expect(document.activeElement).toBe(username));
    expect(username.closest('.ant-form-item')).toHaveClass('is-shake-error');
    expect(password.closest('.ant-form-item')).toHaveClass('is-shake-error');
  });

  it('未启用验证码时保留滑块直接登录', async () => {
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: false });
    render(<LoginPage />);
    await fillCredentials();
    expect(screen.queryByRole('button', { name: /登\s*录/ })).not.toBeInTheDocument();
    expect(mocks.issueCaptchaApi).not.toHaveBeenCalled();

    drag(screen.getByRole('slider'), 0, 260);
    await waitFor(() => expect(mocks.login).toHaveBeenCalledTimes(1));
    expect(mocks.login).toHaveBeenCalledWith(expect.objectContaining({
      captchaId: undefined,
      captchaCode: undefined,
      username: 'admin',
    }));
  });

  it('验证码窗口打开时切换为关闭验证：关闭验证码窗口并切回滑块登录', async () => {
    await renderLogin();
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(screen.getByTestId('login-submit')).toBeInTheDocument();

    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: false, lockMinutes: 30 });
    fireEvent(window, new Event('focus'));

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(screen.queryByAltText('滑块验证')).not.toBeInTheDocument();
    expect(screen.queryByTestId('login-submit')).not.toBeInTheDocument();
    const slider = screen.getByRole('slider');
    expect(slider).toHaveAttribute('aria-valuenow', '0');

    // 滑块重新承担登录入口：拖动到底即可提交，不再携带验证码参数。
    drag(slider, 0, 260);
    await waitFor(() => expect(mocks.login).toHaveBeenCalledTimes(1));
    expect(mocks.login).toHaveBeenCalledWith(expect.objectContaining({
      captchaId: undefined,
      captchaCode: undefined,
      username: 'admin',
    }));
  });

  it('验证码签发被拒（已关闭验证）时立即收起窗口并切回滑块', async () => {
    mocks.loginChallengeApi.mockResolvedValueOnce({ captchaRequired: true, lockMinutes: 30 });
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: false, lockMinutes: 30 });
    mocks.issueCaptchaApi.mockRejectedValueOnce({
      response: { status: 403, data: { code: 50301, message: '登录验证码验证已关闭' } },
    });
    render(<LoginPage />);
    await fillCredentials();
    fireEvent.click(await screen.findByRole('button', { name: /登\s*录/ }));
    await waitFor(() => expect(mocks.issueCaptchaApi).toHaveBeenCalledTimes(1));

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(screen.queryByTestId('login-submit')).not.toBeInTheDocument();
    expect(screen.getByRole('slider')).toBeInTheDocument();
    expect(mocks.login).not.toHaveBeenCalled();
  });

  it('无验证码模式切换回开启验证：滑块控件切回「登录」按钮', async () => {
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: false });
    render(<LoginPage />);
    await fillCredentials();
    const slider = await screen.findByRole('slider');
    drag(slider, 0, 120);
    expect(screen.queryByTestId('login-submit')).not.toBeInTheDocument();

    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: true, lockMinutes: 30 });
    fireEvent(window, new Event('focus'));

    expect(await screen.findByTestId('login-submit')).toBeInTheDocument();
    expect(screen.queryByRole('slider')).not.toBeInTheDocument();
    expect(mocks.login).not.toHaveBeenCalled();
  });

  it('无验证码时滑到尽头且用户名为空则聚焦用户名且不弹出错误 toast', async () => {
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: false });
    render(<LoginPage />);
    const slider = await screen.findByRole('slider');
    drag(slider, 0, 260);
    const username = screen.getByPlaceholderText('用户名');
    await waitFor(() => expect(document.activeElement).toBe(username));
    expect(username.closest('.ant-form-item')).toHaveClass('is-shake-error');
    expect(mocks.error).not.toHaveBeenCalled();
    expect(mocks.login).not.toHaveBeenCalled();
  });

  it('无验证码时滑到尽头且密码为空则聚焦密码且不弹出错误 toast', async () => {
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: false });
    render(<LoginPage />);
    await screen.findByRole('slider');
    fireEvent.change(screen.getByPlaceholderText('用户名'), { target: { value: 'admin' } });
    drag(screen.getByRole('slider'), 0, 260);
    const password = screen.getByPlaceholderText('密码');
    await waitFor(() => expect(document.activeElement).toBe(password));
    expect(mocks.error).not.toHaveBeenCalled();
    expect(mocks.login).not.toHaveBeenCalled();
  });

  it('滑块可拖到最右端,右缘与轨道齐平', async () => {
    await renderLogin();
    const handle = screen.getByRole('slider');
    fireEvent.pointerDown(handle, { clientX: 0, pointerId: 1 });
    fireEvent.pointerMove(handle, { clientX: 262, pointerId: 1 });
    expect(handle).toHaveAttribute('aria-valuenow', '262');
    expect(parseFloat(handle.style.left) + parseFloat(handle.style.width)).toBe(300);
    fireEvent.pointerUp(handle, { clientX: 262, pointerId: 1 });
    await waitFor(() => expect(mocks.login).toHaveBeenCalledWith(expect.objectContaining({ captchaCode: JSON.stringify({ x: 262, y: 46 }) })));
  });

  it('验证中与验证成功状态叠在拼图图片上', async () => {
    let resolveLogin: (value: string) => void = () => {};
    mocks.login.mockImplementationOnce(() => new Promise<string>((resolve) => { resolveLogin = resolve; }));
    await renderLogin();
    drag(screen.getByRole('slider'), 0, 60);
    const verifying = await screen.findByRole('status');
    expect(verifying).toHaveClass('is-verifying');
    expect(verifying.textContent).toContain('正在验证，请稍候');
    expect(verifying.closest('.auth-slide-captcha-stage')).not.toBeNull();
    resolveLogin('/analytics');
    await waitFor(() => expect(screen.getByRole('status')).toHaveClass('is-success'));
    expect(screen.getByText('验证通过').closest('.auth-slide-captcha-stage')).not.toBeNull();
  });

  it('未拖动松手不提交登录', async () => {
    await renderLogin();
    drag(screen.getByRole('slider'), 10, 10);
    expect(mocks.login).not.toHaveBeenCalled();
    expect(screen.getByRole('slider')).toHaveAttribute('aria-valuenow', '0');
  });

  it('拖动松手提交位移与验证码 id,通过后在模态框显示「验证通过」再跳转', async () => {
    await renderLogin();
    drag(screen.getByRole('slider'), 0, 60);
    await waitFor(() => expect(mocks.login).toHaveBeenCalledTimes(1));
    expect(mocks.login).toHaveBeenCalledWith(expect.objectContaining({
      captchaId: 'captcha-1',
      captchaCode: JSON.stringify({ x: 60, y: 46 }),
      username: 'admin',
    }));
    expect(await screen.findByText('验证通过')).toBeInTheDocument();
    expect(mocks.navigate).not.toHaveBeenCalled();
    await waitFor(() => expect(mocks.navigate).toHaveBeenCalledWith('/analytics', { replace: true }), { timeout: 3000 });
  });

  it('本地过期时遮住图片与滑块,点击遮罩才刷新', async () => {
    let currentTime = 1000;
    const nowSpy = vi.spyOn(Date, 'now').mockImplementation(() => currentTime);
    await renderLogin();
    currentTime += 500_000;
    expect(nowSpy).toHaveBeenCalled();
    drag(screen.getByRole('slider'), 0, 60);
    const mask = await screen.findByRole('button', { name: '验证码已失效，点击刷新' });
    expect(mocks.issueCaptchaApi).toHaveBeenCalledTimes(1);
    expect(mocks.login).not.toHaveBeenCalled();
    expect(mocks.error).not.toHaveBeenCalled();
    fireEvent.click(mask);
    await waitFor(() => expect(mocks.issueCaptchaApi).toHaveBeenCalledTimes(2));
    expect(screen.queryByRole('button', { name: '验证码已失效，点击刷新' })).not.toBeInTheDocument();
  });

  it('锁定进度条以固定锁定时长为满格，而非首次见到的剩余时间', async () => {
    const lockMinutes = 5;
    const totalMs = lockMinutes * 60 * 1000;
    const remainingMs = 30_000;
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: true, lockMinutes });
    mocks.login.mockRejectedValueOnce({
      response: {
        data: {
          code: 42301,
          message: '密码错误次数过多',
          data: {
            captchaRequired: true,
            kind: 'lock',
            retryAfterSeconds: remainingMs / 1000,
            lockedUntil: new Date(Date.now() + remainingMs).toISOString(),
          },
        },
      },
    });
    await renderLogin();
    drag(screen.getByRole('slider'), 0, 60);
    await waitFor(() => expect(document.querySelector('.auth-login-lock-progress')).not.toBeNull());
    const bar = document.querySelector('.auth-login-lock-progress') as HTMLElement;
    expect(loginLockProgressScale(remainingMs, totalMs)).toBeCloseTo(0.1, 5);
    const scale = parseFloat(bar.style.transform.replace('scaleX(', '').replace(')', ''));
    expect(scale).toBeGreaterThan(0.08);
    expect(scale).toBeLessThanOrEqual(0.1);
    expect(bar.style.background).toContain(loginLockAccentFromRatio(scale));
  });

  it('resolveLockTotalMs 忽略 retryAfterSeconds，仅用配置的锁定时长', () => {
    const configuredMs = 5 * 60 * 1000;
    expect(resolveLockTotalMs({ kind: 'lock', retryAfterSeconds: 30 }, configuredMs)).toBe(configuredMs);
    expect(resolveLockTotalMs({ kind: 'cooldown', retryAfterSeconds: 3 }, configuredMs)).toBe(3000);
  });

  it('刷新后会话内恢复锁定进度比例', async () => {
    const totalMs = ACCOUNT_LOCK_DURATION_MS;
    const remainingMs = totalMs / 2;
    const lockUntil = Date.now() + remainingMs;
    window.localStorage.setItem(REMEMBER_ME_KEY, 'admin');
    window.sessionStorage.setItem(
      `LOGIN_LOCK_STATE_${location.hostname}`,
      JSON.stringify({ lockUntil, lockTotalMs: totalMs, lockedUsername: 'admin' }),
    );
    render(<LoginPage />);
    await waitFor(() => expect(screen.getByPlaceholderText('用户名')).toHaveValue('admin'));
    await waitFor(() => expect(document.querySelector('.auth-login-lock-progress')).not.toBeNull());
    const bar = document.querySelector('.auth-login-lock-progress') as HTMLElement;
    expect(parseFloat(bar.style.transform.replace('scaleX(', '').replace(')', ''))).toBeCloseTo(0.5, 1);
  });

  it('锁定状态下退回表单且「登录」按钮切换为倒计时面板', async () => {
    mocks.login.mockRejectedValueOnce({
      response: {
        data: {
          code: 42301,
          message: '密码错误次数过多',
          data: { captchaRequired: true, kind: 'lock', lockedUntil: new Date(Date.now() + 60_000).toISOString() },
        },
      },
    });
    await renderLogin();
    drag(screen.getByRole('slider'), 0, 60);
    await waitFor(() => expect(screen.getByTestId('login-submit')).toBeDisabled());
    expect(screen.getByPlaceholderText('密码')).toHaveValue('pass1234');
    // 锁定态由倒计时面板承载，不再叠加会遮挡它的红色 toast
    expect(mocks.error).not.toHaveBeenCalled();
    expect(screen.getByTestId('login-lock-countdown')).toHaveTextContent(/\d{2}:\d{2}/);
  });

  it('423 锁定错误改用倒计时面板且不再弹 toast', async () => {
    mocks.login.mockRejectedValueOnce({
      response: {
        data: {
          code: 42301,
          message: '账号已锁定，请稍后再试',
          data: { captchaRequired: true, kind: 'lock', lockedUntil: new Date(Date.now() + 60_000).toISOString() },
        },
      },
    });
    await renderLogin();
    drag(screen.getByRole('slider'), 0, 60);
    await waitFor(() => expect(screen.getByTestId('login-submit')).toBeDisabled());
    expect(mocks.error).not.toHaveBeenCalled();
    expect(screen.queryByTestId('login-lock-toast')).not.toBeInTheDocument();
    // 锁定后按钮整体切换为倒计时面板：不再显示「登录」，而是锁图标 + 文案 + 倒计时
    expect(screen.getByTestId('login-submit')).not.toHaveTextContent(/^登\s*录$/);
    expect(screen.getByTestId('login-submit')).toHaveTextContent('尝试次数过多');
    expect(screen.getByTestId('login-lock-countdown')).toHaveTextContent(/\d{2}:\d{2}/);
    expect(document.querySelector('.auth-login-lock-progress')).not.toBeNull();
  });

  it('无验证码模式锁定后整条滑块切换为倒计时面板', async () => {
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: false });
    mocks.login.mockRejectedValueOnce({
      response: {
        data: {
          code: 42301,
          message: '密码错误次数过多',
          data: { kind: 'lock', lockedUntil: new Date(Date.now() + 60_000).toISOString() },
        },
      },
    });
    render(<LoginPage />);
    await fillCredentials();
    const handle = await screen.findByRole('slider');
    drag(handle, 0, 260);
    await waitFor(() => expect(handle.parentElement).toHaveClass('is-disabled'));
    expect(handle).toBeDisabled();
    expect(mocks.error).not.toHaveBeenCalled();
    expect(screen.queryByTestId('login-lock-toast')).not.toBeInTheDocument();
    expect(screen.getByTestId('login-lock-countdown')).toHaveTextContent(/尝试次数过多/);
    expect(screen.getByTestId('login-lock-countdown')).toHaveTextContent(/\d{2}:\d{2}/);
    expect(document.querySelector('.auth-login-lock-progress')).not.toBeNull();
  });

  it('账号被锁定后换成其他账号，登录按钮恢复可用', async () => {
    mocks.login.mockRejectedValueOnce({
      response: {
        data: {
          code: 42301,
          message: '密码错误次数过多',
          data: { captchaRequired: true, kind: 'lock', lockedUntil: new Date(Date.now() + 600_000).toISOString() },
        },
      },
    });
    await renderLogin();
    drag(screen.getByRole('slider'), 0, 60);
    await waitFor(() => expect(screen.getByTestId('login-submit')).toBeDisabled());

    // Switching to a different account must lift the per-account lock.
    fireEvent.change(screen.getByPlaceholderText('用户名'), { target: { value: 'another_user' } });
    await waitFor(() => expect(screen.getByTestId('login-submit')).not.toBeDisabled());

    // Switching back to the locked account restores the lock.
    fireEvent.change(screen.getByPlaceholderText('用户名'), { target: { value: 'admin' } });
    await waitFor(() => expect(screen.getByTestId('login-submit')).toBeDisabled());
  });

  it('重复的松手与取消事件不会重复登录', async () => {
    await renderLogin();
    const handle = screen.getByRole('slider');
    fireEvent.pointerDown(handle, { clientX: 0, pointerId: 1 });
    fireEvent.pointerUp(handle, { clientX: 60, pointerId: 1 });
    fireEvent.pointerUp(handle, { clientX: 60, pointerId: 1 });
    fireEvent.pointerCancel(handle, { pointerId: 1 });
    await waitFor(() => expect(mocks.login).toHaveBeenCalledTimes(1));
  });

  it('键盘方向键和回车也能完成验证', async () => {
    await renderLogin();
    const handle = screen.getByRole('slider');
    fireEvent.keyDown(handle, { key: 'ArrowRight' });
    expect(handle).toHaveAttribute('aria-valuenow', '8');
    fireEvent.keyDown(handle, { key: 'Enter' });
    await waitFor(() => expect(mocks.login).toHaveBeenCalledTimes(1));
    expect(mocks.login).toHaveBeenCalledWith(expect.objectContaining({ captchaCode: JSON.stringify({ x: 8, y: 46 }) }));
  });
});

describe('LoginPage 点选与旋转验证', () => {
  beforeAll(() => {
    Object.defineProperty(Element.prototype, 'setPointerCapture', { configurable: true, value: vi.fn() });
    Object.defineProperty(Element.prototype, 'releasePointerCapture', { configurable: true, value: vi.fn() });
    Object.defineProperty(Element.prototype, 'hasPointerCapture', { configurable: true, value: () => false });
  });

  beforeEach(() => {
    window.localStorage.clear();
    window.sessionStorage.clear();
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: true, lockMinutes: 30 });
    mocks.publicAuthProvidersApi.mockResolvedValue([]);
    mocks.getTenantContextApi.mockResolvedValue({ resolved: false, tenantId: 0, slug: '', name: '' });
    mocks.login.mockResolvedValue('/analytics');
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
    vi.restoreAllMocks();
  });

  it('点选样式按顺序点满字符后 1 秒自动提交，且不提供重置/确认按钮', async () => {
    mocks.issueCaptchaApi.mockImplementation(() => Promise.resolve(clickCaptchaResult()));
    await renderLogin();

    expect(await screen.findByText('请依次点击图中字符，点满后自动登录，再次点击标记可取消')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /重\s*置/ })).toBeNull();
    expect(screen.queryByRole('button', { name: /确\s*认/ })).toBeNull();

    const stage = document.querySelector('.auth-click-captcha-stage') as HTMLElement;
    vi.spyOn(stage, 'getBoundingClientRect').mockReturnValue({
      left: 0, top: 0, width: 300, height: 150, right: 300, bottom: 150, x: 0, y: 0,
      toJSON: () => ({}),
    } as DOMRect);
    fireEvent.click(stage, { clientX: 30, clientY: 45 });
    expect(document.querySelectorAll('.auth-click-captcha-marker')).toHaveLength(1);
    expect(mocks.login).not.toHaveBeenCalled();

    fireEvent.click(stage, { clientX: 90, clientY: 75 });
    expect(document.querySelectorAll('.auth-click-captcha-marker')).toHaveLength(2);
    // 最后一个字落下后先等 1 秒，期间尚未提交登录。
    expect(mocks.login).not.toHaveBeenCalled();

    await waitFor(() => expect(mocks.login).toHaveBeenCalledWith(expect.objectContaining({
      captchaCode: JSON.stringify({ points: [[30, 45], [90, 75]] }),
    })), { timeout: 2500 });
  });

  it('点选样式再次点击已选标记可取消该点，并取消待自动提交', async () => {
    mocks.issueCaptchaApi.mockImplementation(() => Promise.resolve({ ...clickCaptchaResult(), challengeLen: 3 }));
    await renderLogin();

    const stage = await waitFor(() => {
      const node = document.querySelector('.auth-click-captcha-stage') as HTMLElement;
      expect(node).not.toBeNull();
      return node;
    });
    vi.spyOn(stage, 'getBoundingClientRect').mockReturnValue({
      left: 0, top: 0, width: 300, height: 150, right: 300, bottom: 150, x: 0, y: 0,
      toJSON: () => ({}),
    } as DOMRect);
    fireEvent.click(stage, { clientX: 30, clientY: 45 });
    fireEvent.click(stage, { clientX: 90, clientY: 75 });
    fireEvent.click(stage, { clientX: 150, clientY: 105 });
    expect(document.querySelectorAll('.auth-click-captcha-marker')).toHaveLength(3);

    // 命中第一个标记附近（容差范围内）即取消该点，而非新增。
    fireEvent.mouseMove(stage, { clientX: 34, clientY: 48 });
    expect(document.querySelectorAll('.auth-click-captcha-marker.is-removable')).toHaveLength(1);
    fireEvent.click(stage, { clientX: 34, clientY: 48 });

    const markers = document.querySelectorAll('.auth-click-captcha-marker');
    expect(markers).toHaveLength(2);
    expect(Array.from(markers).map((node) => node.textContent)).toEqual(['1', '2']);
    expect(document.querySelector('.auth-click-captcha-marker.is-removable')).toBeNull();

    // 取消后待提交定时器被清掉：超过 1 秒也不会自动登录。
    await new Promise((resolve) => setTimeout(resolve, 1200));
    expect(mocks.login).not.toHaveBeenCalled();

    // 补回最后一个字后重新计时，1 秒后自动提交重排后的顺序。
    fireEvent.click(stage, { clientX: 30, clientY: 45 });
    expect(document.querySelectorAll('.auth-click-captcha-marker')).toHaveLength(3);
    await waitFor(() => expect(mocks.login).toHaveBeenCalledWith(expect.objectContaining({
      captchaCode: JSON.stringify({ points: [[90, 75], [150, 105], [30, 45]] }),
    })), { timeout: 2500 });
  });

  it('点选样式验证失败后清空已选标记并显示错误，锁定倒计时结束再刷新', async () => {
    mocks.issueCaptchaApi.mockImplementation(() => Promise.resolve(clickCaptchaResult()));
    mocks.login.mockImplementationOnce(() => Promise.reject({
      response: {
        data: {
          code: 40002,
          message: '验证码错误',
          data: {
            captchaRequired: true,
            captchaError: 'invalid',
            kind: 'cooldown',
            retryAfterSeconds: 2,
            lockedUntil: new Date(Date.now() + 1500).toISOString(),
          },
        },
      },
    }));
    await renderLogin();

    const stage = document.querySelector('.auth-click-captcha-stage') as HTMLElement;
    vi.spyOn(stage, 'getBoundingClientRect').mockReturnValue({
      left: 0, top: 0, width: 300, height: 150, right: 300, bottom: 150, x: 0, y: 0,
      toJSON: () => ({}),
    } as DOMRect);
    fireEvent.click(stage, { clientX: 30, clientY: 45 });
    fireEvent.click(stage, { clientX: 90, clientY: 75 });
    await waitFor(() => expect(mocks.login).toHaveBeenCalledTimes(1), { timeout: 2500 });

    // 失败后立即清空旧点选标记，并在图片下方显示错误信息。
    const errorHint = () => document.querySelector('.auth-click-captcha-hint.is-error');
    await waitFor(() => expect(errorHint()).toHaveTextContent('验证未通过，请重试'));
    expect(document.querySelectorAll('.auth-click-captcha-marker')).toHaveLength(0);

    // 锁定倒计时未结束前（超过原来的 1.2 秒自动刷新点）不会提前换图。
    await new Promise((resolve) => setTimeout(resolve, 1400));
    expect(mocks.issueCaptchaApi).toHaveBeenCalledTimes(1);
    expect(errorHint()).toHaveTextContent('验证未通过，请重试');

    // 倒计时结束后才刷新，新图上不残留旧标记。
    await waitFor(() => expect(mocks.issueCaptchaApi).toHaveBeenCalledTimes(2), { timeout: 3500 });
    await waitFor(() => expect(document.querySelectorAll('.auth-click-captcha-marker')).toHaveLength(0));
  });

  it('旋转样式按住图片直接拖拽旋转，松手即提交角度，不再渲染滑块轨道', async () => {
    mocks.issueCaptchaApi.mockImplementation(() => Promise.resolve(rotateCaptchaResult()));
    await renderLogin();

    expect(await screen.findByText('按住图片拖动旋转，摆正后松手提交')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /确\s*认/ })).toBeNull();
    expect(screen.queryByRole('button', { name: /重\s*置/ })).toBeNull();
    expect(document.querySelector('.auth-slide-captcha-track')).toBeNull();

    const stage = document.querySelector('.auth-rotate-captcha-stage') as HTMLElement;
    vi.spyOn(stage, 'getBoundingClientRect').mockReturnValue({
      left: 0, top: 0, width: 220, height: 220, right: 220, bottom: 220, x: 0, y: 0,
      toJSON: () => ({}),
    } as DOMRect);
    // 中心 (110,110)：从右侧水平方向（0°）拖到正下方（+90°）。
    fireEvent.pointerDown(stage, { clientX: 220, clientY: 110, pointerId: 1 });
    fireEvent.pointerMove(stage, { clientX: 110, clientY: 220, pointerId: 1 });
    expect(stage).toHaveAttribute('aria-valuenow', '90');
    fireEvent.pointerUp(stage, { clientX: 110, clientY: 220, pointerId: 1 });

    await waitFor(() => expect(mocks.login).toHaveBeenCalledWith(expect.objectContaining({
      captchaCode: JSON.stringify({ angle: 90 }),
    })));
  });

  it('旋转样式逆时针拖拽，负角度提交时折算为 0–360', async () => {
    mocks.issueCaptchaApi.mockImplementation(() => Promise.resolve(rotateCaptchaResult()));
    await renderLogin();

    const stage = await waitFor(() => {
      const node = document.querySelector('.auth-rotate-captcha-stage') as HTMLElement;
      expect(node).not.toBeNull();
      return node;
    });
    vi.spyOn(stage, 'getBoundingClientRect').mockReturnValue({
      left: 0, top: 0, width: 220, height: 220, right: 220, bottom: 220, x: 0, y: 0,
      toJSON: () => ({}),
    } as DOMRect);
    // 从右侧水平方向（0°）逆时针拖到正上方（-90°），提交时折算为 270°。
    fireEvent.pointerDown(stage, { clientX: 220, clientY: 110, pointerId: 1 });
    fireEvent.pointerMove(stage, { clientX: 110, clientY: 0, pointerId: 1 });
    expect(stage).toHaveAttribute('aria-valuenow', '270');
    fireEvent.pointerUp(stage, { clientX: 110, clientY: 0, pointerId: 1 });

    await waitFor(() => expect(mocks.login).toHaveBeenCalledWith(expect.objectContaining({
      captchaCode: JSON.stringify({ angle: 270 }),
    })));
  });

  it('旋转样式键盘方向键步进，回车提交当前角度', async () => {
    mocks.issueCaptchaApi.mockImplementation(() => Promise.resolve(rotateCaptchaResult()));
    await renderLogin();

    const stage = await waitFor(() => {
      const node = document.querySelector('.auth-rotate-captcha-stage') as HTMLElement;
      expect(node).not.toBeNull();
      return node;
    });
    expect(stage).toHaveAttribute('role', 'slider');
    expect(stage).toHaveAttribute('aria-valuemin', '0');
    expect(stage).toHaveAttribute('aria-valuemax', '360');
    // Shift 大步 30°，普通步进 5°，反向回退后回车提交 25°。
    fireEvent.keyDown(stage, { key: 'ArrowRight', shiftKey: true });
    expect(stage).toHaveAttribute('aria-valuenow', '30');
    fireEvent.keyDown(stage, { key: 'ArrowLeft' });
    expect(stage).toHaveAttribute('aria-valuenow', '25');
    fireEvent.keyDown(stage, { key: 'Enter' });

    await waitFor(() => expect(mocks.login).toHaveBeenCalledWith(expect.objectContaining({
      captchaCode: JSON.stringify({ angle: 25 }),
    })));
  });
});

describe('LoginPage 社交账号登录图标', () => {
  beforeEach(() => {
    window.localStorage.clear();
    mocks.publicAuthProvidersApi.mockResolvedValue([
      { id: 1, providerType: 'github' },
      { id: 2, providerType: 'google' },
    ]);
    mocks.getTenantContextApi.mockResolvedValue({ resolved: false, tenantId: 0, slug: '', name: '' });
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: false });
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('每个社交登录按钮前显示对应 provider 图标', async () => {
    render(<LoginPage />);
    const github = await screen.findByRole('button', { name: /GitHub/ });
    expect(github).toHaveClass('auth-oauth-provider');
    const icon = github.querySelector('.auth-oauth-provider-icon');
    expect(icon).not.toBeNull();
    expect(icon?.querySelector('svg')).not.toBeNull();

    const google = await screen.findByRole('button', { name: /Google/ });
    expect(google.querySelector('.auth-oauth-provider-icon')).not.toBeNull();
  });

  it('只显示图标不显示厂商名称，无障碍名称由目录标签解析并按类型去重', async () => {
    mocks.publicAuthProvidersApi.mockResolvedValue([
      { id: 1, providerType: 'github' },
      { id: 2, providerType: 'github' },
      { id: 3, providerType: 'wechat' },
    ]);
    render(<LoginPage />);
    const buttons = await screen.findAllByRole('button', { name: /GitHub|微信扫码/ });
    expect(buttons).toHaveLength(2);
    expect(buttons[0]).toHaveAccessibleName('GitHub');
    expect(buttons[0].textContent).toBe('');
    expect(buttons[0].querySelector('.auth-oauth-provider-icon svg')).not.toBeNull();
    expect(buttons[1]).toHaveAccessibleName('微信扫码');
    expect(buttons[1].textContent).toBe('');
    expect(buttons[1].querySelector('.auth-oauth-provider-icon svg')).not.toBeNull();
  });
});

describe('登录页忘记密码入口显隐', () => {
  beforeEach(() => {
    window.localStorage.clear();
    window.sessionStorage.clear();
    mocks.issueCaptchaApi.mockResolvedValue(captchaResult());
    mocks.publicAuthProvidersApi.mockResolvedValue([]);
    mocks.getTenantContextApi.mockResolvedValue({ resolved: false, tenantId: 0, slug: '', name: '' });
    mocks.login.mockResolvedValue('/analytics');
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it.each(['sms', 'email'] as const)('passwordResetChannel=%s 时显示忘记密码链接并指向 /auth/forgot-password', async (channel) => {
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: false, lockMinutes: 30, passwordResetChannel: channel });
    render(<LoginPage />);
    const link = await screen.findByRole('link', { name: '忘记密码' });
    expect(link).toHaveAttribute('href', '/auth/forgot-password');
  });

  it('passwordResetChannel 为空字符串时不显示忘记密码链接', async () => {
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: false, lockMinutes: 30, passwordResetChannel: '' });
    render(<LoginPage />);
    await waitFor(() => expect(mocks.loginChallengeApi).toHaveBeenCalledTimes(1));
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(screen.queryByRole('link', { name: '忘记密码' })).not.toBeInTheDocument();
  });

  it('login-challenge 接口失败时不显示忘记密码链接（fail-closed）', async () => {
    mocks.loginChallengeApi.mockRejectedValue(new Error('network down'));
    render(<LoginPage />);
    await waitFor(() => expect(mocks.loginChallengeApi).toHaveBeenCalledTimes(1));
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(screen.queryByRole('link', { name: '忘记密码' })).not.toBeInTheDocument();
  });
});

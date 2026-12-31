import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { authToast } from '@/components/auth/AuthToast';
import { ForgotPasswordPage } from './ForgotPasswordPage';

const mocks = vi.hoisted(() => ({
  loginChallengeApi: vi.fn(),
  sendPasswordResetCodeApi: vi.fn(),
  confirmPasswordResetApi: vi.fn(),
  issueCaptchaApi: vi.fn(),
  navigate: vi.fn(),
}));

vi.mock('@/api/auth', () => ({
  loginChallengeApi: mocks.loginChallengeApi,
  sendPasswordResetCodeApi: mocks.sendPasswordResetCodeApi,
  confirmPasswordResetApi: mocks.confirmPasswordResetApi,
  issueCaptchaApi: mocks.issueCaptchaApi,
}));

vi.mock('react-router-dom', async (importOriginal) => {
  const actual = await importOriginal<typeof import('react-router-dom')>();
  return { ...actual, useNavigate: () => mocks.navigate };
});

vi.mock('@/layout/AuthLayout', () => ({
  AuthLayout: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  AuthTitle: ({ title, subtitle }: { title?: string; subtitle?: string }) => (
    <div>
      <h2>{title}</h2>
      {subtitle ? <p>{subtitle}</p> : null}
    </div>
  ),
}));

function renderPage() {
  return render(
    <MemoryRouter initialEntries={['/auth/forgot-password']}>
      <ForgotPasswordPage />
    </MemoryRouter>,
  );
}

function fillField(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

describe('ForgotPasswordPage', () => {
  beforeEach(() => {
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: false, passwordResetChannel: 'sms', passwordMinLength: 8 });
    mocks.sendPasswordResetCodeApi.mockResolvedValue({ success: true, cooldownSeconds: 60, expiresIn: 600 });
    mocks.confirmPasswordResetApi.mockResolvedValue({ success: true, reloginRequired: true, username: 'alice' });
    mocks.issueCaptchaApi.mockResolvedValue({
      captchaId: 'cap-reset-1',
      captchaType: 'slide',
      imageBase64: 'data:image/svg+xml;base64,AAAA',
      pieceBase64: 'data:image/svg+xml;base64,BBBB',
      width: 300,
      height: 150,
      pieceSize: 60,
      pieceTop: 46,
      expiresIn: 300,
    });
  });

  afterEach(() => {
    cleanup();
    authToast.clear();
    vi.clearAllMocks();
  });

  it('passwordResetChannel 为空时显示未开启提示且不渲染找回表单', async () => {
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: false, passwordResetChannel: '' });
    renderPage();
    expect(await screen.findByText('找回密码暂未开启')).toBeInTheDocument();
    expect(screen.queryByLabelText('手机号')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('邮箱')).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: '返回登录' })).toHaveAttribute('href', '/auth/login');
  });

  it('login-challenge 请求失败时同样关闭表单（fail-closed）', async () => {
    mocks.loginChallengeApi.mockRejectedValue(new Error('network'));
    renderPage();
    expect(await screen.findByText('找回密码暂未开启')).toBeInTheDocument();
  });

  it('短信通道：无 label 样式、短信副标题与密码占位符正确，一次提交重置后展示脱敏摘要成功页并跳回登录', async () => {
    const { container } = renderPage();
    expect(await screen.findByLabelText('手机号')).toBeInTheDocument();
    expect(container.querySelector('label')).toBeNull();
    expect(container.querySelector('.auth-form-card')).not.toBeNull();
    expect(screen.getByText('通过账号绑定的手机号验证身份后设置新密码')).toBeInTheDocument();
    expect(screen.getByPlaceholderText('新密码')).toBeInTheDocument();
    expect(screen.getByPlaceholderText('确认新密码')).toBeInTheDocument();
    expect(screen.getByPlaceholderText('验证码')).toBeInTheDocument();

    fillField('手机号', '13800138000');
    fireEvent.click(screen.getByRole('button', { name: '获取验证码' }));

    await waitFor(() =>
      expect(mocks.sendPasswordResetCodeApi).toHaveBeenCalledWith({
        target: '13800138000',
        captchaId: undefined,
        captchaCode: undefined,
      }),
    );
    expect(screen.queryByText(/验证码已发送/)).not.toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole('button', { name: /秒后重发/ })).toBeDisabled());

    fillField('验证码', '123456');
    fillField('新密码', 'NewPass2@b');
    fillField('确认新密码', 'NewPass2@b');
    fireEvent.click(screen.getByRole('button', { name: '重置密码' }));

    expect(await screen.findByText('密码已重置')).toBeInTheDocument();
    expect(screen.getByText('所有设备均已退出登录，请使用新密码重新登录。')).toBeInTheDocument();
    expect(mocks.confirmPasswordResetApi).toHaveBeenCalledWith({
      target: '13800138000',
      code: '123456',
      newPassword: 'NewPass2@b',
    });
    expect(container.querySelector('.auth-oauth-result-card.is-success')).not.toBeNull();
    expect(container.querySelector('.auth-oauth-result-emblem')).not.toBeNull();
    expect(screen.getByText('通过账号绑定的手机号验证身份后设置新密码')).toBeInTheDocument();
    const summary = container.querySelector('.auth-oauth-result-details');
    expect(summary?.textContent).toContain('alice');
    expect(summary?.textContent).toContain('绑定手机');
    expect(summary?.textContent).toContain('138****8000');
    expect(summary?.textContent).not.toContain('13800138000');
    const goToLoginButton = screen.getByRole('button', { name: '前往登录页' });
    expect(goToLoginButton.querySelector('svg')).not.toBeNull();
    fireEvent.click(goToLoginButton);
    expect(mocks.navigate).toHaveBeenCalledWith('/auth/login');
  });

  it('邮箱通道：显示邮箱副标题，提交失败用浮层 toast 报错且不改变卡片结构与宽度', async () => {
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: false, passwordResetChannel: 'email', passwordMinLength: 10 });
    mocks.confirmPasswordResetApi.mockRejectedValue({ response: { data: { code: 40001, message: '验证码无效或已过期' } } });
    const { container } = renderPage();
    expect(await screen.findByLabelText('邮箱')).toBeInTheDocument();
    expect(screen.getByText('通过账号绑定的邮箱验证身份后设置新密码')).toBeInTheDocument();
    const cardBefore = container.querySelector('.auth-form-card');
    expect(cardBefore).not.toBeNull();

    fillField('邮箱', 'alice@example.com');
    fillField('验证码', '654321');
    fillField('新密码', 'EmailPass2@a');
    fillField('确认新密码', 'EmailPass2@a');
    fireEvent.click(screen.getByRole('button', { name: '重置密码' }));

    const toastMessage = await screen.findByText('验证码无效或已过期');
    // Toast mounts in the absolute-positioned .auth-toast-layer over the submit
    // action surface (out of flow, 100% width), never as an inline block that
    // pushes or widens the form card or inputs.
    expect(toastMessage.closest('.auth-toast-layer')).not.toBeNull();
    expect(container.querySelector('.auth-form-card')).toBe(cardBefore);
    expect(cardBefore?.querySelector('.ant-alert-error')).toBeNull();
    expect(mocks.navigate).not.toHaveBeenCalled();
  });

  it('开启图形验证码时先弹验证弹窗，完成滑块后才调用发送接口', async () => {
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: true, passwordResetChannel: 'sms' });
    renderPage();
    await screen.findByLabelText('手机号');
    fillField('手机号', '13800138000');
    fireEvent.click(await screen.findByRole('button', { name: '获取验证码' }));

    const slider = await screen.findByRole('slider');
    expect(mocks.sendPasswordResetCodeApi).not.toHaveBeenCalled();
    fireEvent.keyDown(slider, { key: 'ArrowRight', keyCode: 39, code: 'ArrowRight' });

    fireEvent.click(screen.getByRole('button', { name: /确\s*认/ }));
    await waitFor(() =>
      expect(mocks.sendPasswordResetCodeApi).toHaveBeenCalledWith({
        target: '13800138000',
        captchaId: 'cap-reset-1',
        captchaCode: expect.stringContaining('"x"'),
      }),
    );
  });

  it('旋转验证码按住图片拖拽旋转，不渲染滑块，确认后提交角度', async () => {
    Object.defineProperty(Element.prototype, 'setPointerCapture', { configurable: true, value: vi.fn() });
    Object.defineProperty(Element.prototype, 'releasePointerCapture', { configurable: true, value: vi.fn() });
    Object.defineProperty(Element.prototype, 'hasPointerCapture', { configurable: true, value: () => false });
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: true, passwordResetChannel: 'sms' });
    mocks.issueCaptchaApi.mockResolvedValue({
      captchaId: 'cap-reset-rotate',
      captchaType: 'rotate',
      imageBase64: 'data:image/svg+xml;base64,AAAA',
      pieceBase64: 'data:image/svg+xml;base64,BBBB',
      width: 220,
      height: 220,
      pieceSize: 0,
      pieceTop: 0,
      expiresIn: 300,
    });
    renderPage();
    await screen.findByLabelText('手机号');
    fillField('手机号', '13800138000');
    fireEvent.click(await screen.findByRole('button', { name: '获取验证码' }));

    const stage = await waitFor(() => {
      const node = document.querySelector('.reset-captcha-rotate-stage') as HTMLElement;
      expect(node).not.toBeNull();
      return node;
    });
    expect(screen.getByText('按住图片拖动旋转，摆正后点击确认')).toBeInTheDocument();
    expect(document.querySelector('.ant-slider')).toBeNull();
    expect(screen.queryByRole('button', { name: /确\s*认/ })).toBeDisabled();

    vi.spyOn(stage, 'getBoundingClientRect').mockReturnValue({
      left: 0, top: 0, width: 220, height: 220, right: 220, bottom: 220, x: 0, y: 0,
      toJSON: () => ({}),
    } as DOMRect);
    // 中心 (110,110)：从右侧水平方向（0°）拖到正下方（+90°）。
    fireEvent.pointerDown(stage, { clientX: 220, clientY: 110, pointerId: 1 });
    fireEvent.pointerMove(stage, { clientX: 110, clientY: 220, pointerId: 1 });
    expect(stage).toHaveAttribute('aria-valuenow', '90');
    fireEvent.pointerUp(stage, { clientX: 110, clientY: 220, pointerId: 1 });

    fireEvent.click(screen.getByRole('button', { name: /确\s*认/ }));
    await waitFor(() =>
      expect(mocks.sendPasswordResetCodeApi).toHaveBeenCalledWith({
        target: '13800138000',
        captchaId: 'cap-reset-rotate',
        captchaCode: JSON.stringify({ angle: 90 }),
      }),
    );
  });

  it('旋转验证码支持键盘方向键微调，负角度折算为 0–360', async () => {
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: true, passwordResetChannel: 'sms' });
    mocks.issueCaptchaApi.mockResolvedValue({
      captchaId: 'cap-reset-rotate-kb',
      captchaType: 'rotate',
      imageBase64: 'data:image/svg+xml;base64,AAAA',
      pieceBase64: 'data:image/svg+xml;base64,BBBB',
      width: 220,
      height: 220,
      pieceSize: 0,
      pieceTop: 0,
      expiresIn: 300,
    });
    renderPage();
    await screen.findByLabelText('手机号');
    fillField('手机号', '13800138000');
    fireEvent.click(await screen.findByRole('button', { name: '获取验证码' }));

    const stage = await waitFor(() => {
      const node = document.querySelector('.reset-captcha-rotate-stage') as HTMLElement;
      expect(node).not.toBeNull();
      return node;
    });
    // 逆时针 5° 折算显示为 355°；Shift 大步 +30° 后净角度 25°，确认提交 25°。
    fireEvent.keyDown(stage, { key: 'ArrowLeft' });
    expect(stage).toHaveAttribute('aria-valuenow', '355');
    fireEvent.keyDown(stage, { key: 'ArrowRight', shiftKey: true });
    expect(stage).toHaveAttribute('aria-valuenow', '25');
    fireEvent.click(screen.getByRole('button', { name: /确\s*认/ }));
    await waitFor(() =>
      expect(mocks.sendPasswordResetCodeApi).toHaveBeenCalledWith({
        target: '13800138000',
        captchaId: 'cap-reset-rotate-kb',
        captchaCode: JSON.stringify({ angle: 25 }),
      }),
    );
  });

  it('验证码为空提交时校验错误在控件下方内联显示，不走浮层 toast', async () => {
    const { container } = renderPage();
    await screen.findByLabelText('手机号');
    fillField('手机号', '13800138000');
    fillField('新密码', 'NewPass2@b');
    fillField('确认新密码', 'NewPass2@b');
    fireEvent.click(screen.getByRole('button', { name: '重置密码' }));

    const inlineError = await screen.findByText('请输入验证码');
    expect(inlineError.closest('.ant-form-item-explain-error')).not.toBeNull();
    expect(container.querySelector('.auth-toast-layer')?.textContent ?? '').not.toContain('请输入验证码');
    expect(mocks.confirmPasswordResetApi).not.toHaveBeenCalled();
  });

  it('邮箱通道重置成功后结果页展示「绑定邮箱」及脱敏邮箱', async () => {
    mocks.loginChallengeApi.mockResolvedValue({ captchaRequired: false, passwordResetChannel: 'email', passwordMinLength: 8 });
    const { container } = renderPage();
    expect(await screen.findByLabelText('邮箱')).toBeInTheDocument();
    fillField('邮箱', 'alice@example.com');
    fillField('验证码', '654321');
    fillField('新密码', 'EmailPass2@a');
    fillField('确认新密码', 'EmailPass2@a');
    fireEvent.click(screen.getByRole('button', { name: '重置密码' }));

    expect(await screen.findByText('密码已重置')).toBeInTheDocument();
    const summary = container.querySelector('.auth-oauth-result-details');
    expect(summary?.textContent).toContain('绑定邮箱');
    expect(summary?.textContent).toContain('a***e@example.com');
    expect(summary?.textContent).not.toContain('alice@example.com');
  });
});

import type { ReactNode } from 'react';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  listResourceApi: vi.fn(),
  createResourceApi: vi.fn(),
  updateResourceApi: vi.fn(),
  deleteResourceApi: vi.fn(),
  updateResourceEnabledApi: vi.fn(),
  apiGet: vi.fn(),
  messageError: vi.fn(),
  uploadStorageFileApi: vi.fn(),
  compressImageFile: vi.fn(),
}));

vi.mock('antd', async (importOriginal) => {
  const actual = await importOriginal<typeof import('antd')>();
  return {
    ...actual,
    App: Object.assign(
      ({ children }: { children?: ReactNode }) => <>{children}</>,
      {
        useApp: () => ({
          message: { success: vi.fn(), error: mocks.messageError, warning: vi.fn(), info: vi.fn() },
          modal: {},
          notification: {},
        }),
      },
    ),
  };
});

vi.mock('@/api/system', () => ({
  listResourceApi: mocks.listResourceApi,
  deleteResourceApi: mocks.deleteResourceApi,
  createResourceApi: mocks.createResourceApi,
  updateResourceApi: mocks.updateResourceApi,
  updateResourceEnabledApi: mocks.updateResourceEnabledApi,
  updateResourceVisibleApi: vi.fn(),
  getResourceApi: vi.fn(),
  listConfigsApi: vi.fn(),
  updateConfigApi: vi.fn(),
  getMailStatusApi: vi.fn().mockResolvedValue({ configured: true }),
  getSmsStatusApi: vi.fn().mockResolvedValue({ configured: true }),
  authProviderCatalogApi: vi.fn().mockResolvedValue([]),
  listMailTemplatesApi: vi.fn().mockResolvedValue([]),
  getMailTemplateContentApi: vi.fn(),
  getSmsTemplateContentApi: vi.fn(),
  listSmsTemplatesApi: vi.fn().mockResolvedValue([]),
  listStorageConfigsApi: vi.fn().mockResolvedValue([]),
  uploadStorageFileApi: mocks.uploadStorageFileApi,
  parseStorageFileId: () => null,
  storageFileContentUrl: (id: number) => `/system/files/${id}/content`,
  toAbsoluteHttpUrl: (value: string) => value,
}));
vi.mock('@/api/request', () => ({
  apiGet: mocks.apiGet,
  apiDelete: vi.fn(),
  apiPost: vi.fn(),
  apiPut: vi.fn(),
  requestClient: { get: vi.fn().mockResolvedValue({ data: new Blob() }) },
}));
vi.mock('@/utils/compress-image', () => ({
  compressImageFile: mocks.compressImageFile,
}));
vi.mock('@/stores/access', () => ({ hasAccessByCodes: () => true }));
vi.mock('@/stores/preferences', () => ({
  effectiveDark: () => false,
  usePreferencesStore: Object.assign(
    (selector: (state: unknown) => unknown) =>
      selector({ preferences: { custom: { defaultTableSize: 20, enableFormFullscreen: false } } }),
    { getState: () => ({ preferences: { custom: { defaultTableSize: 20 } } }) },
  ),
}));
vi.mock('@/stores/system-config', () => ({
  useSystemConfigStore: Object.assign(
    (selector: (state: unknown) => unknown) => selector({ getDateTimeFormat: () => 'YYYY-MM-DD HH:mm:ss' }),
    { getState: () => ({ getDateTimeFormat: () => 'YYYY-MM-DD HH:mm:ss' }) },
  ),
}));
import i18n from '@/i18n';
import {
  LoginConfigPage,
  csvList,
  formatSecondsDuration,
  grantTypeName,
  grantTypeLabel,
  isValidRedirectUri,
  storedUserType,
  surfacesForUserType,
} from './login-config';

describe('login config helpers', () => {
  it('parses comma-separated CSV and arrays into trimmed lists', () => {
    expect(csvList('user_info, openid ,')).toEqual(['user_info', 'openid']);
    expect(csvList([' https://a.test ', '', 'https://b.test'])).toEqual([
      'https://a.test',
      'https://b.test',
    ]);
  });

  it('accepts exact http/https redirect URIs and rejects wildcards or fragments', () => {
    expect(isValidRedirectUri('https://app.example.com/callback')).toBe(true);
    expect(isValidRedirectUri('http://localhost:8080/cb')).toBe(true);
    expect(isValidRedirectUri('https://*.example.com/cb')).toBe(false);
    expect(isValidRedirectUri('https://app.example.com/cb?x=1')).toBe(false);
    expect(isValidRedirectUri('ftp://app.example.com/cb')).toBe(false);
    expect(isValidRedirectUri('not-a-url')).toBe(false);
  });

  it('round-trips account surfaces through the stored userType', () => {
    expect(surfacesForUserType('both')).toEqual(['admin', 'member']);
    expect(surfacesForUserType('admin')).toEqual(['admin']);
    expect(storedUserType(['admin', 'member'])).toBe('both');
    expect(storedUserType(['member'])).toBe('member');
  });

  it('humanizes seconds into duration parts, skipping zero units', () => {
    const units = { year: '年', month: '个月', day: '天', hour: '小时', minute: '分钟', second: '秒' };
    expect(formatSecondsDuration(900, units)).toBe('15分钟');
    expect(formatSecondsDuration(604800, units)).toBe('7天');
    expect(formatSecondsDuration(3661, units)).toBe('1小时 1分钟 1秒');
    expect(formatSecondsDuration(90000, units)).toBe('1天 1小时');
    expect(formatSecondsDuration(0, units)).toBe('');
  });

  it('localizes grant type names without a 模式 suffix and keeps the code only on form labels', () => {
    const zh = (key: string) => i18n.t(key, { lng: 'zh-CN' });
    const en = (key: string) => i18n.t(key, { lng: 'en-US' });
    expect(grantTypeName('authorization_code', zh)).toBe('授权码');
    expect(grantTypeName('refresh_token', zh)).toBe('刷新令牌');
    expect(grantTypeName('client_credentials', zh)).toBe('客户端凭证');
    expect(grantTypeName('authorization_code', en)).toBe('Authorization Code');
    expect(grantTypeLabel('authorization_code', zh)).toBe('授权码 (authorization_code)');
    expect(grantTypeLabel('refresh_token', zh)).toBe('刷新令牌 (refresh_token)');
    expect(grantTypeLabel('client_credentials', en)).toBe('Client Credentials (client_credentials)');
    expect(grantTypeLabel('custom_grant', zh)).toBe('custom_grant');
    expect(grantTypeName('custom_grant', zh)).toBe('custom_grant');
  });
});

describe('LoginConfigPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.compressImageFile.mockImplementation(async (file: Blob) => file);
    mocks.uploadStorageFileApi.mockResolvedValue({
      id: 7,
      url: 'https://cdn.test/files/7/logo.png',
    });
    mocks.listResourceApi.mockResolvedValue([
      {
        id: 1,
        clientId: 'default',
        userType: 'both',
        authorizedGrantTypes: 'authorization_code,refresh_token',
        redirectUris: 'https://portal.example.com/cb',
        scopes: 'user_info',
        autoApproveScopes: '',
        accessTokenValiditySeconds: 900,
        refreshTokenValiditySeconds: 604800,
        builtin: true,
        status: true,
        enabled: true,
      },
    ]);
  });

  afterEach(async () => {
    cleanup();
    await i18n.changeLanguage('zh-CN');
  });

  it('lists OAuth2 applications as a single flat tab without nested sections', async () => {
    render(<LoginConfigPage />);
    await waitFor(() => expect(mocks.listResourceApi).toHaveBeenCalledWith(
      '/system/oauth2-clients',
      expect.anything(),
    ));
    expect(await screen.findByText('default')).toBeTruthy();
    expect(screen.getByText('是')).toBeTruthy();
    expect(screen.getByText('15分钟')).toBeTruthy();
    expect(screen.getByText('7天')).toBeTruthy();
    expect(screen.queryByText('回调地址白名单')).toBeNull();
    expect(screen.queryByText('https://portal.example.com/cb')).toBeNull();
    expect(screen.queryByText('令牌管理')).toBeNull();
    expect(screen.queryByText('登录方式与策略')).toBeNull();
    expect(mocks.apiGet).not.toHaveBeenCalled();
  });

  it('formats list TTLs as year/month/day/hour/minute/second and hides zero durations', async () => {
    mocks.listResourceApi.mockResolvedValue([
      {
        id: 1, clientId: 'default', userType: 'both',
        authorizedGrantTypes: 'authorization_code,refresh_token',
        redirectUris: '', scopes: 'user_info', autoApproveScopes: '',
        accessTokenValiditySeconds: 90061, refreshTokenValiditySeconds: 36720000,
        builtin: true, status: true, enabled: true,
      },
      {
        id: 2, clientId: 'zero_ttl', userType: 'both',
        authorizedGrantTypes: 'authorization_code,refresh_token',
        redirectUris: '', scopes: 'user_info', autoApproveScopes: '',
        accessTokenValiditySeconds: 0, refreshTokenValiditySeconds: 0,
        builtin: false, status: true, enabled: true,
      },
    ]);
    render(<LoginConfigPage />);
    await screen.findByText('default');

    expect(screen.getByText('1天 1小时 1分钟 1秒')).toBeTruthy();
    expect(screen.getByText('1年 2个月')).toBeTruthy();
    const zeroRow = screen.getByText('zero_ttl').closest('tr');
    expect(zeroRow).toBeTruthy();
    const cells = Array.from(zeroRow!.querySelectorAll('td')).map((td) => td.textContent?.trim());
    expect(cells[3]).toBe('—');
    expect(cells[4]).toBe('—');
  });

  it('renders only the three configured helper texts and puts the Remark field last', async () => {
    render(<LoginConfigPage />);
    await screen.findByText('default');

    fireEvent.click(screen.getByRole('button', { name: '新增' }));
    const drawer = await screen.findByRole('dialog');

    // 说明文字走 Form.Item extra 小字，而不是控件占位符。
    const extras = Array.from(drawer.querySelectorAll('.ant-form-item-extra')).map(
      (el) => el.textContent ?? '',
    );
    expect(extras).toHaveLength(3);
    expect(extras[0]).toMatch(/^2–64 位字母、数字、下划线或连字符，创建后不可修改/);
    expect(extras.slice(1)).toEqual([
      '输入 http(s) 地址后回车添加',
      '输入 scope 编码后回车添加；留空表示不限制',
    ]);

    const labels = Array.from(drawer.querySelectorAll('.ant-form-item'))
      .map((item) => item.querySelector('label')?.textContent?.trim())
      .filter(Boolean);
    expect(labels[labels.length - 1]).toBe('备注');
    expect(labels).not.toContain('应用名称');
    expect(labels).toContain('客户端图标');
  });

  it('shows a list status switch, locks the built-in client and persists toggles', async () => {
    mocks.updateResourceEnabledApi.mockResolvedValue(undefined);
    mocks.listResourceApi.mockResolvedValue([
      {
        id: 1, clientId: 'default', userType: 'both',
        authorizedGrantTypes: 'authorization_code,refresh_token',
        redirectUris: '', scopes: 'user_info', autoApproveScopes: '',
        accessTokenValiditySeconds: 900, refreshTokenValiditySeconds: 604800,
        builtin: true, status: true, enabled: true,
      },
      {
        id: 2, clientId: 'portal_app', userType: 'both',
        authorizedGrantTypes: 'authorization_code,refresh_token',
        redirectUris: '', scopes: 'user_info', autoApproveScopes: '',
        accessTokenValiditySeconds: 900, refreshTokenValiditySeconds: 604800,
        builtin: false, status: true, enabled: true,
      },
    ]);
    render(<LoginConfigPage />);
    await screen.findByText('portal_app');

    const headers = Array.from(document.querySelectorAll('thead th')).map((th) => th.textContent?.trim());
    expect(headers[headers.length - 2]).toBe('状态');
    expect(headers[headers.length - 1]).toBe('操作');
    const switches = screen.getAllByRole('switch');
    expect(switches).toHaveLength(2);
    expect(switches[0]).toBeDisabled();
    expect(switches[1]).toHaveAttribute('aria-checked', 'true');
    fireEvent.click(switches[1]);
    await waitFor(() => expect(mocks.updateResourceEnabledApi).toHaveBeenCalledWith(
      '/system/oauth2-clients', 2, false,
    ));
  });

  it('uses a password control for the secret and shows config-style number inputs with duration notes', async () => {
    render(<LoginConfigPage />);
    await screen.findByText('default');

    fireEvent.click(screen.getByRole('button', { name: '新增' }));
    const drawer = await screen.findByRole('dialog');

    const secretInput = within(drawer).getByLabelText('客户端密钥');
    expect(secretInput.getAttribute('type')).toBe('password');

    const accessInput = within(drawer).getByLabelText('访问令牌有效期');
    const refreshInput = within(drawer).getByLabelText('刷新令牌有效期');
    expect(accessInput.closest('.ant-input-number')?.querySelector('.ant-input-number-suffix')?.textContent).toBe('秒');
    expect(refreshInput.closest('.ant-input-number')?.querySelector('.ant-input-number-suffix')?.textContent).toBe('秒');
    expect(drawer.querySelectorAll('.number-stepper')).toHaveLength(0);
    expect(Array.from(drawer.querySelectorAll('.number-input-note')).map((el) => el.textContent)).toEqual([
      '15分钟',
      '7天',
    ]);
  });

  it('sends the edited form payload on create', async () => {
    mocks.createResourceApi.mockResolvedValue({ id: 9 });
    render(<LoginConfigPage />);
    await screen.findByText('default');

    fireEvent.click(screen.getByRole('button', { name: '新增' }));
    const drawer = await screen.findByRole('dialog');
    fireEvent.change(within(drawer).getByLabelText('客户端标识'), { target: { value: 'my_app' } });
    fireEvent.change(within(drawer).getByLabelText('客户端密钥'), { target: { value: 's3cr3t' } });
    fireEvent.change(within(drawer).getByLabelText('备注'), { target: { value: '内部使用' } });
    fireEvent.mouseDown(within(drawer).getByRole('combobox', { name: '授权类型' }));
    fireEvent.click(await screen.findByTitle('授权码 (authorization_code)'));
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(mocks.createResourceApi).toHaveBeenCalled());
    expect(mocks.createResourceApi.mock.calls[0][1]).toMatchObject({
      clientId: 'my_app',
      description: '内部使用',
      status: true,
      userType: 'both',
      authorizedGrantTypes: 'authorization_code',
      scopes: '',
    });
  });

  it('sends the edited form payload on update', async () => {
    mocks.updateResourceApi.mockResolvedValue(undefined);
    render(<LoginConfigPage />);
    await screen.findByText('default');

    fireEvent.click(screen.getByRole('button', { name: '修改' }));
    const drawer = await screen.findByRole('dialog');
    fireEvent.change(within(drawer).getByLabelText('备注'), { target: { value: '改名后的应用' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(mocks.updateResourceApi).toHaveBeenCalled());
    expect(mocks.updateResourceApi.mock.calls[0][2]).toMatchObject({
      description: '改名后的应用',
      clientId: 'default',
      userType: 'both',
    });
  });

  it('saves pasted logo, tags and conditional authorities on create', async () => {
    mocks.createResourceApi.mockResolvedValue({ id: 10 });
    render(<LoginConfigPage />);
    await screen.findByText('default');

    fireEvent.click(screen.getByRole('button', { name: '新增' }));
    const drawer = await screen.findByRole('dialog');
    fireEvent.change(within(drawer).getByLabelText('客户端标识'), { target: { value: 'portal_app' } });
    fireEvent.change(within(drawer).getByLabelText('客户端密钥'), { target: { value: 's3cr3t' } });

    // 应用图标走图片上传控件：Ctrl+V 粘贴剪贴板图片直接上传替换。
    const file = new File([new Uint8Array([1, 2, 3])], 'logo.png', { type: 'image/png' });
    const pasteEvent = new Event('paste', { bubbles: true, cancelable: true }) as Event & {
      clipboardData: DataTransfer;
    };
    Object.defineProperty(pasteEvent, 'clipboardData', {
      value: { files: [file], items: [{ kind: 'file', getAsFile: () => file }] },
    });
    document.dispatchEvent(pasteEvent);
    await waitFor(() => expect(mocks.uploadStorageFileApi).toHaveBeenCalled());

    // Tags inputs: Enter validates and adds the item.
    const redirectInput = within(drawer).getByRole('combobox', { name: '回调地址白名单' });
    fireEvent.change(redirectInput, { target: { value: 'https://portal.example.com/cb' } });
    fireEvent.keyDown(redirectInput, { key: 'Enter', keyCode: 13, which: 13 });

    const scopeInput = within(drawer).getByRole('combobox', { name: '允许的 scope' });
    fireEvent.change(scopeInput, { target: { value: 'openid' } });
    fireEvent.keyDown(scopeInput, { key: 'Enter', keyCode: 13, which: 13 });

    // Grant type select unlocks the conditional authorities field.
    const grantInput = within(drawer).getByRole('combobox', { name: '授权类型' });
    fireEvent.mouseDown(grantInput);
    fireEvent.click(await screen.findByTitle('客户端凭证 (client_credentials)'));
    fireEvent.mouseEnter(screen.getByText('权限约束', { selector: '.config-form-extra-tip' }));
    await waitFor(() => expect(screen.getByText(/权限码需匹配/)).toBeTruthy());

    const authorityInput = within(drawer).getByRole('combobox', { name: '权限约束' });
    fireEvent.change(authorityInput, { target: { value: 'system:config:query' } });
    fireEvent.keyDown(authorityInput, { key: 'Enter', keyCode: 13, which: 13 });

    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(mocks.createResourceApi).toHaveBeenCalled());
    expect(mocks.createResourceApi.mock.calls[0][1]).toMatchObject({
      clientId: 'portal_app',
      logo: 'https://cdn.test/files/7/logo.png',
      redirectUris: 'https://portal.example.com/cb',
      scopes: expect.stringContaining('openid'),
      authorities: 'system:config:query',
    });
  });

  it('starts create with empty grant types and scopes, and allows saving without scopes', async () => {
    mocks.createResourceApi.mockResolvedValue({ id: 11 });
    render(<LoginConfigPage />);
    await screen.findByText('default');

    fireEvent.click(screen.getByRole('button', { name: '新增' }));
    const drawer = await screen.findByRole('dialog');
    const grantField = within(drawer).getByRole('combobox', { name: '授权类型' }).closest('.ant-form-item')!;
    const scopeField = within(drawer).getByRole('combobox', { name: '允许的 scope' }).closest('.ant-form-item')!;
    expect(grantField.querySelectorAll('.ant-select-selection-item')).toHaveLength(0);
    expect(scopeField.querySelectorAll('.ant-select-selection-item')).toHaveLength(0);

    fireEvent.change(within(drawer).getByLabelText('客户端标识'), { target: { value: 'no_scope_app' } });
    fireEvent.mouseDown(within(drawer).getByRole('combobox', { name: '授权类型' }));
    fireEvent.click(await screen.findByTitle('刷新令牌 (refresh_token)'));
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(mocks.createResourceApi).toHaveBeenCalled());
    expect(mocks.createResourceApi.mock.calls[0][1]).toMatchObject({
      clientId: 'no_scope_app',
      authorizedGrantTypes: 'refresh_token',
      scopes: '',
    });
  });

  it('preserves the disabled status when editing a client', async () => {
    mocks.listResourceApi.mockResolvedValue([
      {
        id: 2,
        clientId: 'disabled_app',
        userType: 'admin',
        authorizedGrantTypes: 'client_credentials',
        redirectUris: '',
        scopes: 'user_info',
        autoApproveScopes: '',
        authorities: 'system:config:query',
        secret: 's3cr3t',
        accessTokenValiditySeconds: 900,
        refreshTokenValiditySeconds: 604800,
        builtin: false,
        status: false,
      },
    ]);
    mocks.updateResourceApi.mockResolvedValue(undefined);
    render(<LoginConfigPage />);
    await screen.findByText('disabled_app');

    fireEvent.click(screen.getByRole('button', { name: '修改' }));
    const drawer = await screen.findByRole('dialog');
    expect(within(drawer).getByLabelText('客户端密钥')).toHaveValue('s3cr3t');
    expect(drawer.querySelector('.storage-image-upload')?.textContent?.trim()).toBe('');
    fireEvent.change(within(drawer).getByLabelText('备注'), { target: { value: '停用应用改名' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(mocks.updateResourceApi).toHaveBeenCalled());
    expect(mocks.updateResourceApi.mock.calls[0][2]).toMatchObject({
      description: '停用应用改名',
      status: false,
      authorizedGrantTypes: 'client_credentials',
      authorities: 'system:config:query',
    });
  });

  it('marks the secret required and blocks saving when grants include non-refresh_token', async () => {
    render(<LoginConfigPage />);
    await screen.findByText('default');

    fireEvent.click(screen.getByRole('button', { name: '新增' }));
    const drawer = await screen.findByRole('dialog');
    const secretLabel = within(drawer)
      .getByLabelText('客户端密钥')
      .closest('.ant-form-item')
      ?.querySelector('label');
    expect(secretLabel?.classList.contains('ant-form-item-required')).toBe(false);

    fireEvent.mouseDown(within(drawer).getByRole('combobox', { name: '授权类型' }));
    fireEvent.click(await screen.findByTitle('授权码 (authorization_code)'));
    expect(secretLabel?.classList.contains('ant-form-item-required')).toBe(true);

    fireEvent.change(within(drawer).getByLabelText('客户端标识'), { target: { value: 'portal_app' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    expect(await within(drawer).findByText('请输入客户端密钥')).toBeTruthy();
    expect(mocks.createResourceApi).not.toHaveBeenCalled();
  });

  it('does not require a secret for the built-in default client', async () => {
    render(<LoginConfigPage />);
    await screen.findByText('default');

    fireEvent.click(screen.getByRole('button', { name: '修改' }));
    const drawer = await screen.findByRole('dialog');
    const secretLabel = within(drawer)
      .getByLabelText('客户端密钥')
      .closest('.ant-form-item')
      ?.querySelector('label');
    expect(secretLabel?.classList.contains('ant-form-item-required')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(mocks.updateResourceApi).toHaveBeenCalled());
  });

  it('updates the secret requirement when grant types change and saves the new value', async () => {
    mocks.createResourceApi.mockResolvedValue({ id: 11 });
    render(<LoginConfigPage />);
    await screen.findByText('default');

    fireEvent.click(screen.getByRole('button', { name: '新增' }));
    const drawer = await screen.findByRole('dialog');
    const secretLabel = () => within(drawer)
      .getByLabelText('客户端密钥')
      .closest('.ant-form-item')
      ?.querySelector('label');
    expect(secretLabel()?.classList.contains('ant-form-item-required')).toBe(false);

    const grantInput = within(drawer).getByRole('combobox', { name: '授权类型' });
    fireEvent.mouseDown(grantInput);
    fireEvent.click(await screen.findByTitle('授权码 (authorization_code)'));
    fireEvent.mouseDown(grantInput);
    fireEvent.click(await screen.findByTitle('刷新令牌 (refresh_token)'));
    expect(secretLabel()?.classList.contains('ant-form-item-required')).toBe(true);
    fireEvent.mouseDown(grantInput);
    const codeOption = await waitFor(() => {
      const option = Array.from(document.querySelectorAll('.ant-select-item-option'))
        .find((el) => el.textContent === '授权码 (authorization_code)');
      if (!option) throw new Error('authorization_code option not found');
      return option;
    });
    fireEvent.click(codeOption);

    expect(secretLabel()?.classList.contains('ant-form-item-required')).toBe(false);
    fireEvent.change(within(drawer).getByLabelText('客户端标识'), { target: { value: 'refresh_client' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(mocks.createResourceApi).toHaveBeenCalled());
    expect(mocks.createResourceApi.mock.calls[0][1]).toMatchObject({
      clientId: 'refresh_client',
      authorizedGrantTypes: 'refresh_token',
    });
  });

  it('does not require a secret when only refresh_token is enabled', async () => {
    mocks.listResourceApi.mockResolvedValue([
      {
        id: 3,
        clientId: 'refresh_only',
        userType: 'both',
        authorizedGrantTypes: 'refresh_token',
        redirectUris: '',
        scopes: 'user_info',
        autoApproveScopes: '',
        secret: '',
        accessTokenValiditySeconds: 900,
        refreshTokenValiditySeconds: 604800,
        builtin: false,
        status: true,
      },
    ]);
    mocks.updateResourceApi.mockResolvedValue(undefined);
    render(<LoginConfigPage />);
    await screen.findByText('refresh_only');

    fireEvent.click(screen.getByRole('button', { name: '修改' }));
    const drawer = await screen.findByRole('dialog');
    const secretLabel = within(drawer)
      .getByLabelText('客户端密钥')
      .closest('.ant-form-item')
      ?.querySelector('label');
    expect(secretLabel?.classList.contains('ant-form-item-required')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(mocks.updateResourceApi).toHaveBeenCalled());
  });

  it('shows localized grant names without codes and tagged account surfaces in the list', async () => {
    render(<LoginConfigPage />);
    await screen.findByText('default');

    const grantCell = screen.getByText('授权码、刷新令牌');
    expect(grantCell.getAttribute('title')).toBeNull();
    expect(screen.queryByText(/authorization_code/)).toBeNull();
    expect(screen.queryByText(/refresh_token/)).toBeNull();

    const adminTag = screen.getByText('用户');
    const memberTag = screen.getByText('会员');
    expect(adminTag.classList.contains('ant-tag')).toBe(true);
    expect(adminTag.getAttribute('title')).toBeNull();
    expect(memberTag.classList.contains('ant-tag')).toBe(true);
    expect(memberTag.getAttribute('title')).toBeNull();
    fireEvent.mouseEnter(adminTag.closest('.list-tag-cell')!);
    expect(await screen.findByText('平台用户、平台会员')).toBeTruthy();
  });

  it('uses English names in English list and keeps canonical codes in the form payload', async () => {
    await i18n.changeLanguage('en-US');
    mocks.createResourceApi.mockResolvedValue({ id: 12 });
    render(<LoginConfigPage />);
    await screen.findByText('default');

    expect(screen.getByText('Authorization Code, Refresh Token')).toBeTruthy();
    expect(screen.queryByText(/authorization_code/)).toBeNull();
    expect(screen.getByText('User').getAttribute('title')).toBeNull();
    expect(screen.getByText('Member').getAttribute('title')).toBeNull();
    fireEvent.mouseEnter(screen.getByText('User').closest('.list-tag-cell')!);
    expect(await screen.findByText('Platform user, Platform member')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    const drawer = await screen.findByRole('dialog');
    const grantInput = within(drawer).getByRole('combobox', { name: 'Grant Types' });
    fireEvent.mouseDown(grantInput);
    fireEvent.click(await screen.findByTitle('Client Credentials (client_credentials)'));

    fireEvent.change(within(drawer).getByLabelText('Client ID'), { target: { value: 'en_app' } });
    fireEvent.change(within(drawer).getByLabelText('Client Secret'), { target: { value: 's3cr3t' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));

    await waitFor(() => expect(mocks.createResourceApi).toHaveBeenCalled());
    expect(mocks.createResourceApi.mock.calls[0][1]).toMatchObject({
      clientId: 'en_app',
      authorizedGrantTypes: 'client_credentials',
      scopes: '',
    });
  });
});

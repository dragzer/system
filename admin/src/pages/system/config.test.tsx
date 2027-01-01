import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  authProviderCatalogApi: vi.fn(),
  createResourceApi: vi.fn(),
  deleteDictionaryItemApi: vi.fn(),
  deleteDictionaryTypeApi: vi.fn(),
  getMailTemplateContentApi: vi.fn(),
  getSmsStatusApi: vi.fn(),
  listConfigsApi: vi.fn(),
  listDictionaryTypesApi: vi.fn(),
  listDictionaryItemsApi: vi.fn(),
  listMailTemplatesApi: vi.fn(),
  listResourceApi: vi.fn(),
  previewMailTemplateApi: vi.fn(),
  resetMailTemplateApi: vi.fn(),
  saveMailTemplateContentApi: vi.fn(),
  setDefaultMailConfigApi: vi.fn(),
  setDefaultSmsConfigApi: vi.fn(),
  setMailTemplateEnabledApi: vi.fn(),
  testMailTemplateApi: vi.fn(),
  unsetDefaultMailConfigApi: vi.fn(),
  unsetDefaultSmsConfigApi: vi.fn(),
  updateConfigApi: vi.fn(),
  updateDictionaryItemApi: vi.fn(),
}));

const routerMocks = vi.hoisted(() => ({
  searchParams: new URLSearchParams(),
  setSearchParams: vi.fn(),
  navigate: vi.fn(),
}));
vi.mock('react-router-dom', () => ({
  useSearchParams: () => [routerMocks.searchParams, routerMocks.setSearchParams],
  useNavigate: () => routerMocks.navigate,
  useLocation: () => ({ pathname: '/system/config/index', search: '', state: null, key: 'default' }),
}));

vi.mock('@/api/system', () => ({
  authProviderCatalogApi: apiMocks.authProviderCatalogApi,
  createDictionaryItemApi: vi.fn(),
  createDictionaryTypeApi: vi.fn(),
  createResourceApi: apiMocks.createResourceApi,
  deleteDictionaryItemApi: apiMocks.deleteDictionaryItemApi,
  deleteDictionaryTypeApi: apiMocks.deleteDictionaryTypeApi,
  deleteResourceApi: vi.fn(),
  getMailTemplateContentApi: apiMocks.getMailTemplateContentApi,
  getMailStatusApi: vi.fn().mockResolvedValue({ configured: true }),
  getSmsStatusApi: apiMocks.getSmsStatusApi,
  getResourceApi: vi.fn(),
  listConfigsApi: apiMocks.listConfigsApi,
  listDictionaryItemsApi: apiMocks.listDictionaryItemsApi,
  listDictionaryTypesApi: apiMocks.listDictionaryTypesApi,
  listMailTemplatesApi: apiMocks.listMailTemplatesApi,
  listResourceApi: apiMocks.listResourceApi,
  previewMailTemplateApi: apiMocks.previewMailTemplateApi,
  resetMailTemplateApi: apiMocks.resetMailTemplateApi,
  saveMailTemplateContentApi: apiMocks.saveMailTemplateContentApi,
  setDefaultMailConfigApi: apiMocks.setDefaultMailConfigApi,
  setDefaultSmsConfigApi: apiMocks.setDefaultSmsConfigApi,
  setMailTemplateEnabledApi: apiMocks.setMailTemplateEnabledApi,
  testMailTemplateApi: apiMocks.testMailTemplateApi,
  unsetDefaultMailConfigApi: apiMocks.unsetDefaultMailConfigApi,
  unsetDefaultSmsConfigApi: apiMocks.unsetDefaultSmsConfigApi,
  updateConfigApi: apiMocks.updateConfigApi,
  updateDictionaryItemApi: apiMocks.updateDictionaryItemApi,
  updateDictionaryTypeApi: vi.fn(),
  updateResourceApi: vi.fn(),
  updateResourceEnabledApi: vi.fn(),
  updateResourceStatusApi: vi.fn(),
}));
vi.mock('@/stores/access', () => ({ hasAccessByCodes: () => true }));

// 社交配置入口跟随 social 插件的启用状态；测试默认启用，可按用例改写。
const pluginsState = { enabled: ['social'] as string[] };
vi.mock('@/stores/plugins', () => ({
  usePluginsStore: Object.assign(
    (selector?: (state: typeof pluginsState) => unknown) =>
      selector ? selector(pluginsState) : pluginsState,
    {
      getState: () => pluginsState,
      setState: (patch: Partial<typeof pluginsState>) => Object.assign(pluginsState, patch),
    },
  ),
}));

const preferencesState = {
  preferences: {
    custom: { defaultTableSize: 20, enableFormFullscreen: false },
  },
};
vi.mock('@/stores/preferences', () => ({
  // effectiveDark: light theme so preview srcDoc stays byte-identical to the
  // sent mail shell in tests.
  effectiveDark: () => false,
  usePreferencesStore: Object.assign(
    (selector?: (state: typeof preferencesState) => unknown) => (selector ? selector(preferencesState) : preferencesState),
    { getState: () => preferencesState },
  ),
}));
class ResizeObserverMock {
  disconnect() {}
  observe() {}
  unobserve() {}
}
vi.stubGlobal('ResizeObserver', ResizeObserverMock);
vi.mock('@/components/TablePanel', () => ({
  TablePanel: ({ columns, dataSource }: { columns: Array<{ dataIndex?: string; render?: (value: unknown, row: Record<string, unknown>, index: number) => React.ReactNode }>; dataSource: Array<Record<string, unknown>> }) => <div>{dataSource.map((row, rowIndex) => <div key={String(row.id)}>{columns.map((column, index) => <div key={column.dataIndex || index}>{column.render ? column.render(column.dataIndex ? row[column.dataIndex] : undefined, row, rowIndex) : String(column.dataIndex ? row[column.dataIndex] ?? '' : '')}</div>)}</div>)}</div>,
}));
vi.mock('@/components/Page', () => ({ Page: ({ children }: { children: React.ReactNode }) => <>{children}</> }));

import { ConfigPage } from './config';

describe('ConfigPage form layout', () => {
  afterEach(() => {
    cleanup();
    routerMocks.searchParams = new URLSearchParams();
    pluginsState.enabled = ['social'];
    vi.clearAllMocks();
  });

  const configRows = [
    { id: 1, group: 'security', name: '邀请成员链接有效期', key: 'security.inviteTtlHours', value: '72', valueType: 'number', remark: '邀请链接有效小时数' },
    { id: 3, group: 'security', name: '登录密码最小长度', key: 'security.password.minLength', value: '8', valueType: 'number' },
  ];

  beforeEach(() => {
    sessionStorage.clear();
    routerMocks.navigate.mockReset();
    routerMocks.searchParams = new URLSearchParams();
    apiMocks.getSmsStatusApi.mockResolvedValue({ configured: true });
    apiMocks.listConfigsApi.mockImplementation(async (group?: string) =>
      group === 'security' ? configRows : [],
    );
  });

  it('renders security policy fields and saves only edited values on submit', async () => {
    apiMocks.updateConfigApi.mockResolvedValue(undefined);

    render(<StrictMode><ConfigPage /></StrictMode>);

    await screen.findByText('网站配置');
    // Basic site identity moved to 租户设置; 网站配置 only shows 安全策略.
    expect(screen.queryByText('基础设置')).not.toBeInTheDocument();
    expect(await screen.findByText('安全策略')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '字段说明' })).not.toBeInTheDocument();

    const inviteField = await screen.findByLabelText('邀请成员链接有效期');
    expect(inviteField.closest('.ant-input-number')).toHaveTextContent('小时');
    expect(screen.getByText('范围为 1-720')).toBeInTheDocument();
    fireEvent.change(inviteField, { target: { value: '48' } });
    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));

    await waitFor(() => expect(apiMocks.updateConfigApi).toHaveBeenCalledWith('security.inviteTtlHours', '48'));
    // 未改动的字段不应提交
    expect(apiMocks.updateConfigApi).not.toHaveBeenCalledWith('security.password.minLength', expect.anything());
  });

  it('renders the captcha style as a read-only dropdown and saves the chosen value', async () => {
    apiMocks.updateConfigApi.mockResolvedValue(undefined);
    apiMocks.listConfigsApi.mockImplementation(async (group?: string) =>
      group === 'security'
        ? [{ id: 9, group: 'security', name: '登录验证码样式', key: 'security.captcha.type', value: '1', valueType: 'number' }]
        : [],
    );

    render(<StrictMode><ConfigPage /></StrictMode>);
    // 安全策略 now lives inside the 网站配置 tab; no separate 安全配置 tab.
    expect(screen.queryByText('安全配置')).not.toBeInTheDocument();
    expect(await screen.findByText('安全策略')).toBeInTheDocument();

    const combo = await screen.findByRole('combobox', { name: '登录验证码样式' });
    // 只读下拉：不显示搜索框，选项只能从固定列表里挑。
    expect(combo.closest('.ant-select')).not.toHaveClass('ant-select-show-search');
    expect(document.querySelectorAll('.ant-segmented')).toHaveLength(0);
    fireEvent.mouseDown(combo);
    const off = await screen.findByText('关闭验证', { selector: '.ant-select-item-option-content' });
    fireEvent.click(off);
    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));

    await waitFor(() => expect(apiMocks.updateConfigApi).toHaveBeenCalledWith('security.captcha.type', '0'));
  });

  it('hides 登录验证码有效期 when 登录验证码样式 is 关闭验证', async () => {
    apiMocks.updateConfigApi.mockResolvedValue(undefined);
    apiMocks.listConfigsApi.mockImplementation(async (group?: string) =>
      group === 'security'
        ? [
            { id: 9, group: 'security', name: '登录验证码样式', key: 'security.captcha.type', value: '0', valueType: 'number' },
            { id: 10, group: 'security', name: '登录验证码有效期', key: 'security.captcha.ttlMinutes', value: '5', valueType: 'number' },
          ]
        : [],
    );

    render(<StrictMode><ConfigPage /></StrictMode>);

    const combo = await screen.findByRole('combobox', { name: '登录验证码样式' });
    expect(screen.queryByLabelText('登录验证码有效期')).not.toBeInTheDocument();

    fireEvent.mouseDown(combo);
    fireEvent.click(await screen.findByText('滑动拼图', { selector: '.ant-select-item-option-content' }));
    const ttlField = await screen.findByLabelText('登录验证码有效期');
    expect(ttlField.closest('.ant-input-number')).toHaveTextContent('分钟');
    fireEvent.change(ttlField, { target: { value: '10' } });
    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));

    await waitFor(() => expect(apiMocks.updateConfigApi).toHaveBeenCalledWith('security.captcha.ttlMinutes', '10'));
  });

  it('renders the mail tab as entity configs instead of mail.* key-values', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 1,
        name: '主 SMTP',
        smtpHost: 'smtp.example.com',
        smtpPort: 465,
        encryption: 'tls',
        username: 'noreply@example.com',
        password: 'smtp-secret',
        senderName: '平台',
        senderEmail: 'sender@example.com',
        isDefault: true,
        enabled: true,
      },
    ]);

    render(<StrictMode><ConfigPage /></StrictMode>);
    fireEvent.click(await screen.findByText('邮件配置'));

    expect(await screen.findByText('主 SMTP')).toBeInTheDocument();
    expect(apiMocks.listConfigsApi).not.toHaveBeenCalledWith('mail');
    expect(screen.queryByLabelText('SMTP 服务器')).not.toBeInTheDocument();
    await waitFor(() => expect(routerMocks.setSearchParams).toHaveBeenCalled());
    const nextParams = routerMocks.setSearchParams.mock.calls[0][0] as URLSearchParams;
    expect(nextParams.get('tab')).toBe('mail');
  });

  it('restores the selected tab from the URL instead of falling back to 网站配置', async () => {
    routerMocks.searchParams = new URLSearchParams('tab=mail');
    apiMocks.listResourceApi.mockResolvedValue([
      { id: 7, name: '持久化的 SMTP', smtpHost: 'smtp.example.com', smtpPort: 465, enabled: true },
    ]);

    render(<StrictMode><ConfigPage /></StrictMode>);

    expect(await screen.findByText('持久化的 SMTP')).toBeInTheDocument();
    expect(screen.queryByText('安全策略')).not.toBeInTheDocument();
  });

  it('renders mail templates as a tab next to mail configuration', async () => {
    apiMocks.listMailTemplatesApi.mockResolvedValue([
      {
        code: 'email_change_code',
        name: '邮箱验证码',
        category: 'security',
        disableLocked: true,
        enabled: true,
        langs: ['zh'],
        overridden: false,
        updatedAt: null,
        variables: [],
      },
    ]);

    render(<StrictMode><ConfigPage /></StrictMode>);
    fireEvent.click(await screen.findByText('邮件模板'));

    expect(await screen.findByText('邮箱验证码')).toBeInTheDocument();
    expect(apiMocks.listMailTemplatesApi).toHaveBeenCalled();
    await waitFor(() => expect(routerMocks.setSearchParams).toHaveBeenCalled());
    const nextParams = routerMocks.setSearchParams.mock.calls.at(-1)?.[0] as URLSearchParams;
    expect(nextParams.get('tab')).toBe('mail-template');
  });

  it('opens the mail template tab from the URL', async () => {
    routerMocks.searchParams = new URLSearchParams('tab=mail-template');
    apiMocks.listMailTemplatesApi.mockResolvedValue([]);

    render(<StrictMode><ConfigPage /></StrictMode>);

    await waitFor(() => expect(apiMocks.listMailTemplatesApi).toHaveBeenCalled());
    expect(screen.queryByText('安全策略')).not.toBeInTheDocument();
  });

  it('renders the SMS tab and restores it from the URL', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 9,
        name: '主短信',
        provider: 'aliyun',
        accessKey: 'ak',
        secretKey: 'sk',
        signName: '平台签名',
        templateId: 'SMS_001',
        isDefault: true,
        enabled: true,
      },
    ]);

    render(<StrictMode><ConfigPage /></StrictMode>);
    fireEvent.click(await screen.findByText('短信配置'));

    expect(await screen.findByText('主短信')).toBeInTheDocument();
    expect(apiMocks.listResourceApi).toHaveBeenCalledWith(
      '/system/sms-configs',
      expect.anything(),
    );
    expect(screen.queryByLabelText('SMTP 服务器')).not.toBeInTheDocument();
    await waitFor(() => expect(routerMocks.setSearchParams).toHaveBeenCalled());
    const nextParams = routerMocks.setSearchParams.mock.calls.at(-1)?.[0] as URLSearchParams;
    expect(nextParams.get('tab')).toBe('sms');
  });

  it('opens the SMS tab from the URL', async () => {
    routerMocks.searchParams = new URLSearchParams('tab=sms');
    apiMocks.listResourceApi.mockResolvedValue([]);

    render(<StrictMode><ConfigPage /></StrictMode>);

    expect(await screen.findByRole('button', { name: '新增' })).toBeInTheDocument();
    expect(screen.queryByText('安全策略')).not.toBeInTheDocument();
  });

  it('stays on the SMS config tab after saving a gateway', async () => {
    routerMocks.searchParams = new URLSearchParams('tab=sms');
    // Stale resume left by an older version must never pull the operator away
    // from configuration into SMS test sending.
    sessionStorage.setItem(
      'smsGuard:resume',
      JSON.stringify({ from: '/platform/config?tab=sms-template', action: 'sendTest' }),
    );
    apiMocks.getSmsStatusApi.mockResolvedValue({ configured: true });
    apiMocks.listResourceApi.mockResolvedValue([]);
    apiMocks.createResourceApi.mockResolvedValue({ id: 3 });

    render(<StrictMode><ConfigPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(document.getElementById('name') as HTMLInputElement, {
      target: { value: '主短信' },
    });
    fireEvent.change(document.getElementById('accessKey') as HTMLInputElement, {
      target: { value: 'secret-id' },
    });
    fireEvent.change(document.getElementById('secretKey') as HTMLInputElement, {
      target: { value: 'secret-key' },
    });
    fireEvent.change(document.getElementById('signName') as HTMLInputElement, {
      target: { value: '平台签名' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));

    await waitFor(() => expect(apiMocks.createResourceApi).toHaveBeenCalled());
    expect(routerMocks.navigate).not.toHaveBeenCalled();
  });

  it('places 存储配置 and 社交配置 right after 网站配置', async () => {
    render(<StrictMode><ConfigPage /></StrictMode>);

    await screen.findByText('网站配置');
    const labels = screen.getAllByRole('tab').map((tab) => tab.textContent);
    expect(labels.slice(0, 3)).toEqual(['网站配置', '存储配置', '社交配置']);
  });

  it('opens the social tab from ?tab=social', async () => {
    routerMocks.searchParams = new URLSearchParams('tab=social');
    apiMocks.authProviderCatalogApi.mockResolvedValue([]);
    apiMocks.listResourceApi.mockResolvedValue([]);

    render(<StrictMode><ConfigPage /></StrictMode>);

    expect(await screen.findByText('社交配置列表')).toBeInTheDocument();
    expect(screen.getByRole('tab', { name: '社交配置' })).toHaveAttribute('aria-selected', 'true');
    expect(screen.queryByText('安全策略')).not.toBeInTheDocument();
  });

  it('hides the 社交配置 tab while the social plugin is disabled', async () => {
    pluginsState.enabled = [];
    render(<StrictMode><ConfigPage /></StrictMode>);

    await screen.findByText('网站配置');
    const labels = screen.getAllByRole('tab').map((tab) => tab.textContent);
    expect(labels).not.toContain('社交配置');
  });

  it('falls back to 网站配置 when ?tab=social but the social plugin is disabled', async () => {
    pluginsState.enabled = [];
    routerMocks.searchParams = new URLSearchParams('tab=social');
    render(<StrictMode><ConfigPage /></StrictMode>);

    await waitFor(() => expect(routerMocks.setSearchParams).toHaveBeenCalled());
    const nextParams = routerMocks.setSearchParams.mock.calls.at(-1)?.[0] as URLSearchParams;
    expect(nextParams.get('tab')).not.toBe('social');
    expect(screen.queryByText('社交配置列表')).not.toBeInTheDocument();
    expect(screen.getByText('安全策略')).toBeInTheDocument();
  });

});

describe('网站配置 - 密码找回方式', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('在安全策略小节渲染三选下拉框并仅保存修改值', async () => {
    apiMocks.updateConfigApi.mockResolvedValue(undefined);
    apiMocks.listConfigsApi.mockImplementation(async (group?: string) =>
      group === 'security'
        ? [{ id: 21, group: 'security', name: '密码找回方式', key: 'password.reset.mode', value: 'off', valueType: 'string' }]
        : [],
    );

    render(<StrictMode><ConfigPage /></StrictMode>);

    const securitySection = (await screen.findByText('安全策略')).closest('section')!;
    expect(securitySection).not.toBeNull();
    const combo = await screen.findByRole('combobox', { name: '密码找回方式' });
    expect(securitySection.contains(combo)).toBe(true);
    expect(combo.closest('.ant-select')).not.toHaveClass('ant-select-show-search');
    const extraText = screen.getByText(/所选发送渠道未启用时/);
    expect(extraText).toBeInTheDocument();
    expect(extraText.textContent).not.toContain('右上角保存');

    fireEvent.mouseDown(combo);
    fireEvent.click(await screen.findByText('短信找回', { selector: '.ant-select-item-option-content' }));
    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));

    await waitFor(() => expect(apiMocks.updateConfigApi).toHaveBeenCalledWith('password.reset.mode', 'sms'));
  });
});

import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AuthProviderPage } from './auth-providers';
import {
  authProviderCatalogApi,
  listResourceApi,
  testAuthProviderApi,
  type AuthProviderCatalogItem,
} from '@/api/system';

// useModal is consumed inside AuthProviderPage at render time. Hoist the
// spies and stub the antd Modal export so both the component and this test
// share the same instance.
const { info, update, captureCrud } = vi.hoisted(() => {
  const update = vi.fn();
  const info = vi.fn(() => ({ update, destroy: vi.fn() }));
  const captureCrud = vi.fn();
  return { info, update, captureCrud };
});

vi.mock('antd', async (importOriginal) => {
  const actual = await importOriginal<typeof import('antd')>();
  return {
    ...actual,
    Modal: {
      ...actual.Modal,
      useModal: () => [{ info }, null],
    },
  };
});

vi.mock('@/api/system', () => ({
  testAuthProviderApi: vi.fn(),
  authProviderCatalogApi: vi.fn(() => Promise.resolve([])),
  listResourceApi: vi.fn(() => Promise.resolve({ items: [], page: 1, pageSize: 1000, total: 0 })),
}));

// Render a bare trigger that fires the row's "test connection" action so the
// test reaches runConnectionTest without booting the whole CRUD grid. The
// captured props let field-configuration tests inspect the form without a
// full antd drawer mount.
interface MockCrudProps {
  rowActions: Array<{ onClick: (row: { id: number }) => void }>;
  fields?: MockField[];
  columns?: Array<{ dataIndex?: string }>;
  mapSubmitValues?: (
    values: Record<string, unknown>,
    editing: unknown,
  ) => Record<string, unknown>;
}

vi.mock('@/components/ResourceCrudPage', () => ({
  ResourceCrudPage: (props: MockCrudProps) => {
    captureCrud(props);
    return <button onClick={() => props.rowActions[0].onClick({ id: 7 })}>trigger-test</button>;
  },
}));

vi.mock('@/components/TableEllipsisTip', () => ({
  TableEllipsisTip: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

function mockChecks(overrides: Record<string, boolean> = {}) {
  vi.mocked(testAuthProviderApi).mockImplementation((id, check) => {
    const key = String(check ?? 'credentials');
    const ok = overrides[key] ?? true;
    // Simulate a legacy backend that prefixes every key and returns the same
    // first item even when a step is requested; the UI still labels each row.
    return Promise.resolve({ ok, checks: [{ key: `check_${key}`, ok, detail: '' }] });
  });
}

describe('AuthProviderPage 测试连接弹窗', () => {
  beforeEach(() => {
    info.mockClear();
    update.mockClear();
    captureCrud.mockClear();
    vi.mocked(testAuthProviderApi).mockReset();
    vi.mocked(authProviderCatalogApi).mockReset();
    vi.mocked(listResourceApi).mockReset();
    vi.mocked(authProviderCatalogApi).mockResolvedValue([]);
    vi.mocked(listResourceApi).mockResolvedValue({ items: [], page: 1, pageSize: 1000, total: 0 });
  });

  afterEach(() => cleanup());

  it('一开始就列出全部检查项，当前项旋转，逐项原地更新', async () => {
    mockChecks();

    render(<AuthProviderPage />);
    fireEvent.click(await screen.findByText('trigger-test'));

    expect(info).toHaveBeenCalledTimes(1);
    expect(info).toHaveBeenCalledWith(expect.objectContaining({
      centered: true,
      icon: expect.anything(),
      okButtonProps: { hidden: true },
    }));

    // All three rows exist from the start; the first one spins while pending
    // rows use a neutral clock icon.
    const initial = render(<>{info.mock.calls[0][0].content}</>).container;
    expect(within(initial).getByText('凭据完整性')).toBeInTheDocument();
    expect(within(initial).getByText('端点地址合规')).toBeInTheDocument();
    expect(within(initial).getByText('端点连通性')).toBeInTheDocument();
    expect(initial.querySelectorAll('.anticon-loading')).toHaveLength(1);
    expect(initial.querySelectorAll('.anticon-clock-circle')).toHaveLength(2);
    expect(within(initial).getByText('正在检查…')).toBeInTheDocument();

    // Two updates per probe (start + finish) and one final summary.
    await waitFor(() => expect(update).toHaveBeenCalledTimes(7));
    expect(info).toHaveBeenCalledTimes(1);
    expect(vi.mocked(testAuthProviderApi).mock.calls.map((call) => call[1])).toEqual([
      'credentials',
      'endpoints',
      'reachability',
    ]);
    expect(update).toHaveBeenLastCalledWith(expect.objectContaining({
      title: '配置检查通过',
      okButtonProps: { hidden: false },
      closable: true,
    }));
  });

  it('结果列表里通过的检查打勾、未通过的打叉', async () => {
    mockChecks({ endpoints: false });

    render(<AuthProviderPage />);
    fireEvent.click(await screen.findByText('trigger-test'));

    await waitFor(() => expect(update).toHaveBeenCalledTimes(7));
    const finalPayload = update.mock.calls[update.mock.calls.length - 1][0];
    const { container } = render(<>{finalPayload.content}</>);
    expect(container.querySelectorAll('.anticon-check-circle')).toHaveLength(2);
    expect(container.querySelectorAll('.anticon-close-circle')).toHaveLength(1);
    expect(container.querySelectorAll('.anticon-loading')).toHaveLength(0);
    expect(within(container).getByText('凭据完整性')).toBeInTheDocument();
    expect(within(container).getByText('端点地址合规')).toBeInTheDocument();
    expect(within(container).getByText('端点连通性')).toBeInTheDocument();
    expect(within(container).getByText(/校验客户端 ID/)).toBeInTheDocument();
    expect(within(container).getByText(/请求授权与令牌端点/)).toBeInTheDocument();
    expect(within(container).queryByText(/check_credentials/)).not.toBeInTheDocument();
  });

  it('请求失败时把弹窗更新为失败态而不是卡在 loading', async () => {
    vi.mocked(testAuthProviderApi).mockRejectedValue(new Error('network'));

    render(<AuthProviderPage />);
    fireEvent.click(await screen.findByText('trigger-test'));

    await waitFor(() => expect(update).toHaveBeenCalledTimes(2));
    expect(info).toHaveBeenCalledTimes(1);
    expect(update).toHaveBeenLastCalledWith(expect.objectContaining({
      title: '配置检查未通过',
      okButtonProps: { hidden: false },
    }));
  });
});

function catalogItem(providerType: string, userType: AuthProviderCatalogItem['userType']): AuthProviderCatalogItem {
  return {
    providerType,
    userType,
    labelKey: providerType,
    iconKey: providerType,
    singleInstance: true,
    defaults: { authorizeUrl: '', tokenUrl: '', userInfoUrl: '', scopes: '' },
    fields: [],
    configured: false,
    enabled: false,
    ownerPlugin: 'social',
  };
}

interface MockField {
  key: string;
  options?: Array<{ label: string; value: string }>;
  optionLoader?: (ctx: { values: Record<string, unknown> }) => Promise<Array<{ label: string; value: string }>>;
  disabledOnEdit?: boolean;
  onChange?: (value: unknown, helpers: { setFieldValue: (name: string, value: unknown) => void }) => void;
}

function lastCrudFields(): {
  fields: MockField[];
  defaultValues: Record<string, unknown>;
  columns: Array<{ dataIndex?: string }>;
  mapSubmitValues?: (values: Record<string, unknown>, editing: unknown) => Record<string, unknown>;
} {
  return captureCrud.mock.calls[captureCrud.mock.calls.length - 1][0];
}

describe('AuthProviderPage 适用账号选择项', () => {
  beforeEach(() => {
    info.mockClear();
    update.mockClear();
    captureCrud.mockClear();
    vi.mocked(authProviderCatalogApi).mockReset();
    vi.mocked(listResourceApi).mockReset();
    vi.mocked(authProviderCatalogApi).mockResolvedValue([
      catalogItem('github', 'both'),
      catalogItem('wecom', 'admin'),
      catalogItem('wechat_mini', 'member'),
    ]);
    vi.mocked(listResourceApi).mockResolvedValue({ items: [], page: 1, pageSize: 1000, total: 0 });
  });

  afterEach(() => cleanup());

  it('提供平台用户 / 平台会员 / 两端共用选择项，并按选择过滤厂商', async () => {
    render(<AuthProviderPage />);
    await waitFor(() => expect(captureCrud).toHaveBeenCalled());
    const { fields, defaultValues } = lastCrudFields();
    const userType = fields.find((field) => field.key === 'userType');
    expect(userType).toBeDefined();
    expect(userType?.disabledOnEdit).toBe(true);
    expect(userType?.options).toEqual([
      { label: '平台用户', value: 'admin' },
      { label: '平台会员', value: 'member' },
      { label: '平台用户/会员', value: 'both' },
    ]);
    expect(defaultValues.userType).toBe('admin');

    const providerType = fields.find((field) => field.key === 'providerType');
    expect(providerType?.optionDependencies).toEqual(['userType']);
    const load = providerType?.optionLoader;
    expect(load).toBeDefined();
    expect((await load!({ values: { userType: 'admin' } })).map((item) => item.value)).toEqual(['github', 'wecom']);
    expect((await load!({ values: { userType: 'member' } })).map((item) => item.value)).toEqual(['github', 'wechat_mini']);
    expect((await load!({ values: { userType: 'both' } })).map((item) => item.value)).toEqual(['github']);

    const setFieldValue = vi.fn();
    userType?.onChange?.('member', { setFieldValue });
    expect(setFieldValue).toHaveBeenCalledWith('providerType', undefined);
    expect(setFieldValue).toHaveBeenCalledWith('authorizationUrl', '');

    // Choosing a vendor echoes its intrinsic account surface back to the form.
    setFieldValue.mockClear();
    providerType?.onChange?.('github', { setFieldValue });
    expect(setFieldValue).toHaveBeenCalledWith('userType', 'both');
  });

  it('目录只有一个厂商时锁定该厂商的适用账号，不显示选择项', async () => {
    vi.mocked(authProviderCatalogApi).mockResolvedValue([catalogItem('github', 'both')]);
    render(<AuthProviderPage />);
    await waitFor(() => expect(captureCrud).toHaveBeenCalled());
    const { fields, defaultValues } = lastCrudFields();
    expect(fields.find((field) => field.key === 'userType')).toBeUndefined();
    expect(defaultValues.userType).toBe('both');
  });
});

describe('AuthProviderPage 自定义名称字段移除', () => {
  beforeEach(() => {
    captureCrud.mockClear();
    vi.mocked(authProviderCatalogApi).mockReset();
    vi.mocked(listResourceApi).mockReset();
    vi.mocked(authProviderCatalogApi).mockResolvedValue([
      { ...catalogItem('github', 'both'), labelKey: 'system.settings.authProvider.typeGithub' },
      { ...catalogItem('wecom', 'admin'), labelKey: 'system.settings.authProvider.typeWecom' },
    ]);
    vi.mocked(listResourceApi).mockResolvedValue({ items: [], page: 1, pageSize: 1000, total: 0 });
  });

  afterEach(() => cleanup());

  it('表单与列表均不含自定义名称，提交时由目录标签生成 name', async () => {
    render(<AuthProviderPage />);
    await waitFor(() => expect(captureCrud).toHaveBeenCalled());
    const { fields, columns, mapSubmitValues } = lastCrudFields();
    expect(fields.find((field) => field.key === 'name')).toBeUndefined();
    expect(columns.some((column) => column.dataIndex === 'name')).toBe(false);
    expect(mapSubmitValues).toBeDefined();

    expect(mapSubmitValues!({ providerType: 'github', clientId: 'cid' }, null)).toEqual({
      providerType: 'github',
      clientId: 'cid',
      name: 'GitHub',
    });
    expect(mapSubmitValues!({ providerType: 'wecom' }, null)).toEqual({
      providerType: 'wecom',
      name: '企业微信',
    });
    // Unknown vendor falls back to the stable provider type as the legacy name.
    expect(mapSubmitValues!({ providerType: 'custom' }, null)).toEqual({
      providerType: 'custom',
      name: 'custom',
    });
  });
});

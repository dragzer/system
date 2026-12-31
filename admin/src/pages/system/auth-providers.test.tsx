import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Contact, Users } from 'lucide-react';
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
  columns?: Array<{ dataIndex?: string; title?: string; render?: (value: unknown) => React.ReactNode }>;
  mapRecordValues?: (
    values: Record<string, unknown>,
    record: Record<string, unknown>,
  ) => Record<string, unknown>;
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

function mockProbe(overrides: { ok?: boolean; detail?: string } = {}) {
  vi.mocked(testAuthProviderApi).mockResolvedValue({
    ok: overrides.ok ?? true,
    checks: [
      {
        key: 'reachability',
        ok: overrides.ok ?? true,
        detail: overrides.detail ?? '',
      },
    ],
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

  it('只探测端点连通性：初始为环形进度卡片，完成后原地更新为通过', async () => {
    mockProbe();

    render(<AuthProviderPage />);
    fireEvent.click(await screen.findByText('trigger-test'));

    expect(info).toHaveBeenCalledTimes(1);
    expect(info).toHaveBeenCalledWith(expect.objectContaining({
      centered: true,
      closable: true,
      icon: null,
      okText: '知道了',
      title: null,
      width: 480,
    }));

    // The testing card: ring spinner + headline + hint, no result icons yet.
    const initial = render(<>{info.mock.calls[0][0].content}</>).container;
    expect(within(initial).getByText('正在测试连接…')).toBeInTheDocument();
    expect(within(initial).getByText('请稍候，正在检测授权与令牌端点的连通性。')).toBeInTheDocument();
    expect(initial.querySelector('svg')).not.toBeNull();
    expect(initial.querySelectorAll('.anticon-check-circle')).toHaveLength(0);
    // Credential / URL-policy checks are gone.
    expect(within(initial).queryByText('凭据完整性')).not.toBeInTheDocument();
    expect(within(initial).queryByText('端点地址合规')).not.toBeInTheDocument();

    await waitFor(() => expect(update).toHaveBeenCalledTimes(1));
    // Exactly one request, no per-step check parameter.
    expect(testAuthProviderApi).toHaveBeenCalledTimes(1);
    expect(testAuthProviderApi).toHaveBeenCalledWith(7);
    const finalPayload = update.mock.calls[update.mock.calls.length - 1][0];
    const { container } = render(<>{finalPayload.content}</>);
    expect(within(container).getByText('连接测试通过')).toBeInTheDocument();
    expect(within(container).getByText('授权与令牌端点均可正常访问。')).toBeInTheDocument();
    expect(container.querySelectorAll('.anticon-check-circle')).toHaveLength(1);
  });

  it('端点不可达时展示失败态与技术原因', async () => {
    mockProbe({ ok: false, detail: 'tokenUrl: dial tcp: lookup failed' });

    render(<AuthProviderPage />);
    fireEvent.click(await screen.findByText('trigger-test'));

    await waitFor(() => expect(update).toHaveBeenCalledTimes(1));
    const finalPayload = update.mock.calls[update.mock.calls.length - 1][0];
    const { container } = render(<>{finalPayload.content}</>);
    expect(within(container).getByText('连接测试未通过')).toBeInTheDocument();
    expect(within(container).getByText('tokenUrl: dial tcp: lookup failed')).toBeInTheDocument();
    expect(container.querySelectorAll('.anticon-check-circle')).toHaveLength(0);
    expect(container.querySelectorAll('.anticon-close-circle')).toHaveLength(1);
  });

  it('请求失败时把弹窗更新为失败态而不是卡在 loading', async () => {
    vi.mocked(testAuthProviderApi).mockRejectedValue(new Error('network'));

    render(<AuthProviderPage />);
    fireEvent.click(await screen.findByText('trigger-test'));

    await waitFor(() => expect(update).toHaveBeenCalledTimes(1));
    expect(info).toHaveBeenCalledTimes(1);
    const finalPayload = update.mock.calls[update.mock.calls.length - 1][0];
    const { container } = render(<>{finalPayload.content}</>);
    expect(within(container).getByText('连接测试未通过')).toBeInTheDocument();
    expect(within(container).getByText('端点不可达，请检查网络与配置。')).toBeInTheDocument();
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
  label?: string;
  type?: string;
  mode?: string;
  options?: Array<{ label: string; value: string }>;
  optionDependencies?: string[];
  optionLoader?: (ctx: { values: Record<string, unknown> }) => Promise<Array<{ label: string; value: string }>>;
  disabledOnEdit?: boolean;
  rules?: Array<{ validator: (rule: unknown, value: unknown) => Promise<void> }>;
  onChange?: (value: unknown, helpers: { setFieldValue: (name: string, value: unknown) => void }) => void;
}

function lastCrudFields(): {
  fields: MockField[];
  defaultValues: Record<string, unknown>;
  columns: Array<{ dataIndex?: string; title?: string; render?: (value: unknown) => React.ReactNode }>;
  mapRecordValues?: (values: Record<string, unknown>, record: Record<string, unknown>) => Record<string, unknown>;
  mapSubmitValues?: (values: Record<string, unknown>, editing: unknown) => Record<string, unknown>;
} {
  return captureCrud.mock.calls[captureCrud.mock.calls.length - 1][0];
}

describe('AuthProviderPage 提供商与适用账号', () => {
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

  it('提供商排在第一位并改名为提供商，适用账号为多选卡片', async () => {
    render(<AuthProviderPage />);
    await waitFor(() => expect(captureCrud).toHaveBeenCalled());
    const { fields, columns } = lastCrudFields();
    expect(fields[0].key).toBe('providerType');
    expect(fields[0].label).toBe('提供商');
    expect(fields[0].disabledOnEdit).toBe(true);
    expect(fields[0].options?.map((item) => item.value)).toEqual(['github', 'wecom', 'wechat_mini']);

    const userType = fields.find((field) => field.key === 'userType');
    expect(userType).toBeDefined();
    expect(userType?.label).toBe('适用账号');
    expect(userType?.type).toBe('cards');
    expect(userType?.mode).toBe('multiple');
    expect(userType?.disabledOnEdit).toBe(true);
    expect(userType?.optionDependencies).toEqual(['providerType']);
    expect(columns[0]).toEqual(expect.objectContaining({ dataIndex: 'providerType', title: '提供商' }));
    expect(fields.find((field) => field.key === 'name')).toBeUndefined();
    expect(columns.some((column) => column.dataIndex === 'name')).toBe(false);
  });

  it('按供应商展示平台用户 / 平台会员，并默认勾选该供应商支持的所有适用账号', async () => {
    render(<AuthProviderPage />);
    await waitFor(() => expect(captureCrud).toHaveBeenCalled());
    const { fields, defaultValues } = lastCrudFields();
    const providerType = fields.find((field) => field.key === 'providerType')!;
    const userType = fields.find((field) => field.key === 'userType')!;
    const load = userType.optionLoader!;

    // First vendor (github, both) is preselected, with both cards checked.
    expect(defaultValues.providerType).toBe('github');
    expect(defaultValues.userType).toEqual(['admin', 'member']);
    const cards = (options: Array<{ label: string; value: string; iconNode?: unknown }>) =>
      options.map(({ label, value, iconNode }) => ({
        label,
        value,
        icon: (iconNode as { type?: unknown } | undefined)?.type,
      }));
    // Icons match the menu entries: 平台用户 -> lucide:users, 平台会员 -> lucide:contact.
    expect(cards(await load({ values: { providerType: 'github' } }))).toEqual([
      { label: '平台用户', value: 'admin', icon: Users },
      { label: '平台会员', value: 'member', icon: Contact },
    ]);
    expect(cards(await load({ values: { providerType: 'wecom' } }))).toEqual([
      { label: '平台用户', value: 'admin', icon: Users },
    ]);
    expect(cards(await load({ values: { providerType: 'wechat_mini' } }))).toEqual([
      { label: '平台会员', value: 'member', icon: Contact },
    ]);
    expect(cards(await load({ values: { providerType: undefined } }))).toEqual([
      { label: '平台用户', value: 'admin', icon: Users },
      { label: '平台会员', value: 'member', icon: Contact },
    ]);

    // Picking a vendor default-checks every surface that vendor supports.
    const setFieldValue = vi.fn();
    providerType.onChange?.('wecom', { setFieldValue });
    expect(setFieldValue).toHaveBeenCalledWith('userType', ['admin']);
    setFieldValue.mockClear();
    providerType.onChange?.('wechat_mini', { setFieldValue });
    expect(setFieldValue).toHaveBeenCalledWith('userType', ['member']);
    setFieldValue.mockClear();
    providerType.onChange?.('github', { setFieldValue });
    expect(setFieldValue).toHaveBeenCalledWith('userType', ['admin', 'member']);

    // At least one surface must remain checked: rely on the built-in required
    // rule (empty array fails it) instead of a duplicate custom validator.
    expect(userType.required).toBe(true);
    expect(userType.rules ?? []).toHaveLength(0);
  });

  it('目录只有一个厂商时不显示提供商下拉框，仍按该厂商展示适用账号', async () => {
    vi.mocked(authProviderCatalogApi).mockResolvedValue([catalogItem('wecom', 'admin')]);
    render(<AuthProviderPage />);
    await waitFor(() => expect(captureCrud).toHaveBeenCalled());
    const { fields, defaultValues } = lastCrudFields();
    expect(fields.find((field) => field.key === 'providerType')).toBeUndefined();
    expect(fields.find((field) => field.key === 'userType')?.optionLoader).toBeDefined();
    expect(defaultValues.providerType).toBe('wecom');
    expect(defaultValues.userType).toEqual(['admin']);
  });
});

describe('AuthProviderPage 表单与存储值转换', () => {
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

  it('编辑时展开存储值为多选数组，提交时折叠回 admin / member / both，且不注入 name', async () => {
    render(<AuthProviderPage />);
    await waitFor(() => expect(captureCrud).toHaveBeenCalled());
    const { mapRecordValues, mapSubmitValues } = lastCrudFields();
    expect(mapRecordValues).toBeDefined();
    expect(mapSubmitValues).toBeDefined();

    expect(mapRecordValues!({ userType: 'both' }, {}).userType).toEqual(['admin', 'member']);
    expect(mapRecordValues!({ userType: 'admin' }, {}).userType).toEqual(['admin']);
    expect(mapRecordValues!({ userType: 'member' }, {}).userType).toEqual(['member']);

    expect(mapSubmitValues!({ providerType: 'github', userType: ['admin', 'member'] }, null)).toEqual({
      providerType: 'github',
      userType: 'both',
    });
    expect(mapSubmitValues!({ providerType: 'wecom', userType: ['admin'] }, null)).toEqual({
      providerType: 'wecom',
      userType: 'admin',
    });
    expect(mapSubmitValues!({ providerType: 'wechat_mini', userType: ['member'] }, null)).toEqual({
      providerType: 'wechat_mini',
      userType: 'member',
    });
    expect(mapSubmitValues!({ providerType: 'github', userType: [] }, null)).toEqual({
      providerType: 'github',
      userType: [],
    });
  });

  it('列表适用账号用短名 tag 展示，悬停显示全称', async () => {
    render(<AuthProviderPage />);
    await waitFor(() => expect(captureCrud).toHaveBeenCalled());
    const { columns } = lastCrudFields();
    const userType = columns.find((column) => column.dataIndex === 'userType');
    expect(userType?.render).toBeDefined();

    const { container } = render(<>{userType!.render!('both')}</>);
    const tags = container.querySelectorAll('.ant-tag');
    expect(Array.from(tags).map((tag) => tag.textContent)).toEqual(['用户', '会员']);
    expect(Array.from(tags).map((tag) => tag.getAttribute('title'))).toEqual([null, null]);
    fireEvent.mouseEnter(container.querySelector('.list-tag-cell')!);
    expect(await screen.findByText('平台用户、平台会员')).toBeTruthy();
  });
});

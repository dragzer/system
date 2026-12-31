import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  createResourceApi: vi.fn(),
  listResourceApi: vi.fn(),
  testStorageConfigApi: vi.fn(),
  updateResourceApi: vi.fn(),
  updateResourceEnabledApi: vi.fn(),
}));

const { info, update } = vi.hoisted(() => {
  const update = vi.fn();
  const info = vi.fn(() => ({ update, destroy: vi.fn() }));
  return { info, update };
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
  createResourceApi: apiMocks.createResourceApi,
  deleteResourceApi: vi.fn(),
  getResourceApi: vi.fn(),
  listResourceApi: apiMocks.listResourceApi,
  testStorageConfigApi: apiMocks.testStorageConfigApi,
  updateResourceApi: apiMocks.updateResourceApi,
  updateResourceStatusApi: apiMocks.updateResourceEnabledApi,
  updateResourceEnabledApi: apiMocks.updateResourceEnabledApi,
}));
vi.mock('@/stores/access', () => ({ hasAccessByCodes: () => true }));

const preferencesState = {
  preferences: {
    custom: { defaultTableSize: 20, enableFormFullscreen: false },
  },
};
vi.mock('@/stores/preferences', () => ({
  usePreferencesStore: Object.assign(
    (selector?: (state: typeof preferencesState) => unknown) =>
      selector ? selector(preferencesState) : preferencesState,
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
  TablePanel: ({
    columns,
    dataSource,
  }: {
    columns: Array<{
      dataIndex?: string;
      key?: string;
      render?: (value: unknown, row: Record<string, unknown>) => React.ReactNode;
      title?: React.ReactNode;
    }>;
    dataSource: Array<Record<string, unknown>>;
  }) => (
    <div>
      {dataSource.map((row) => (
        <div key={String(row.id)} data-testid={`row-${row.id}`}>
          {columns.map((column, index) => (
            <div key={String(column.key || column.dataIndex || index)}>
              {column.render
                ? column.render(column.dataIndex ? row[column.dataIndex] : undefined, row)
                : String(column.dataIndex ? (row[column.dataIndex] ?? '') : '')}
            </div>
          ))}
        </div>
      ))}
    </div>
  ),
}));
vi.mock('@/components/Page', () => ({
  Page: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

import { StorageConfigPage } from './storage-config';

describe('StorageConfigPage', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
    info.mockClear();
    update.mockClear();
  });

  it('lists storage fields and tests connection', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 1,
        name: '本地存储',
        storageType: 'local',
        basePath: './data/uploads',
        maxFileSize: 104857600,
        isDefault: true,
        enabled: true,
        useHttps: true,
        privateAccess: true,
      },
    ]);
    apiMocks.testStorageConfigApi.mockResolvedValue({
      ok: true,
      checks: [{ key: 'upload', ok: true, detail: '' }],
    });

    render(
      <StrictMode>
        <StorageConfigPage />
      </StrictMode>,
    );

    const row = await screen.findByTestId('row-1');
    expect(row).toHaveTextContent('本地存储');
    expect(row).toHaveTextContent('100 MB');
    expect(row).toHaveTextContent('./data/uploads');
    expect(within(row).getByRole('img', { name: '默认' })).toBeInTheDocument();
    expect(within(row).getAllByRole('switch')).toHaveLength(1);
    // Default storage cannot be disabled or deleted from the list.
    expect(within(row).getByRole('switch')).toBeDisabled();
    expect(within(row).getByRole('button', { name: '删除' })).toBeDisabled();

    fireEvent.click(screen.getByRole('button', { name: '测试连接' }));
    await waitFor(() => expect(apiMocks.testStorageConfigApi).toHaveBeenCalledWith(1));

    expect(info).toHaveBeenCalledTimes(1);
    expect(info).toHaveBeenCalledWith(expect.objectContaining({
      centered: true,
      closable: true,
      icon: null,
      okText: '知道了',
      title: null,
      width: 480,
    }));
    const initial = render(<>{info.mock.calls[0][0].content}</>).container;
    expect(within(initial).getByText('正在测试连接…')).toBeInTheDocument();
    expect(within(initial).getByText('请稍候，正在上传并下载测试文件以检测存储连通性。')).toBeInTheDocument();
    expect(initial.querySelector('svg')).not.toBeNull();

    await waitFor(() => expect(update).toHaveBeenCalledTimes(1));
    const finalPayload = update.mock.calls[update.mock.calls.length - 1][0];
    const { container } = render(<>{finalPayload.content}</>);
    expect(within(container).getByText('连接测试通过')).toBeInTheDocument();
    expect(within(container).getByText('测试文件上传与下载均正常。')).toBeInTheDocument();
    expect(container.querySelectorAll('.anticon-check-circle')).toHaveLength(1);
  });

  it('shows the failed download detail even when the upload step passed', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      { id: 1, name: '本地存储', storageType: 'local', isDefault: true, enabled: true },
    ]);
    apiMocks.testStorageConfigApi.mockResolvedValue({
      ok: false,
      checks: [
        { key: 'upload', ok: true, detail: '' },
        { key: 'download', ok: false, detail: 'download failed: access denied' },
      ],
    });

    render(
      <StrictMode>
        <StorageConfigPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '测试连接' }));
    await waitFor(() => expect(update).toHaveBeenCalledTimes(1));
    const finalPayload = update.mock.calls[update.mock.calls.length - 1][0];
    const { container } = render(<>{finalPayload.content}</>);
    expect(within(container).getByText('连接测试未通过')).toBeInTheDocument();
    expect(within(container).getByText('download failed: access denied')).toBeInTheDocument();
    expect(container.querySelectorAll('.anticon-close-circle')).toHaveLength(1);
  });

  it('resolves the loading state on transport failure instead of hanging', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      { id: 1, name: '本地存储', storageType: 'local', isDefault: true, enabled: true },
    ]);
    apiMocks.testStorageConfigApi.mockRejectedValue(new Error('network'));

    render(
      <StrictMode>
        <StorageConfigPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '测试连接' }));
    await waitFor(() => expect(update).toHaveBeenCalledTimes(1));
    const finalPayload = update.mock.calls[update.mock.calls.length - 1][0];
    const { container } = render(<>{finalPayload.content}</>);
    expect(within(container).getByText('连接测试未通过')).toBeInTheDocument();
    expect(within(container).getByText('存储读写异常，请检查路径、凭据与网络配置。')).toBeInTheDocument();
  });

  it('leaves the default mark off non-default storage rows', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 2,
        name: '备份存储',
        storageType: 'local',
        basePath: './data/backup',
        maxFileSize: 104857600,
        isDefault: false,
        enabled: true,
        useHttps: true,
        privateAccess: true,
      },
    ]);

    render(
      <StrictMode>
        <StorageConfigPage />
      </StrictMode>,
    );
    const row = await screen.findByTestId('row-2');
    expect(within(row).queryByRole('img', { name: '默认' })).toBeNull();
  });

  it('creates a local storage config with schema fields', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);
    apiMocks.createResourceApi.mockResolvedValue({ id: 2 });

    render(
      <StrictMode>
        <StorageConfigPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).queryByText('状态', { selector: 'label' })).toBeNull();
    const nameInput = document.getElementById('name') as HTMLInputElement;
    const pathInput = document.getElementById('basePath') as HTMLInputElement;
    fireEvent.change(nameInput, { target: { value: '备份盘' } });
    fireEvent.change(pathInput, { target: { value: './data/backup' } });
    // FormDrawer keeps Save in the header trailing slot (no footer).
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() =>
      expect(apiMocks.createResourceApi).toHaveBeenCalledWith(
        '/system/storage-configs',
        expect.objectContaining({
          name: '备份盘',
          storageType: 'local',
          basePath: './data/backup',
          maxFileSize: 104857600,
          useHttps: true,
          privateAccess: true,
          isDefault: false,
          enabled: true,
        }),
      ),
    );
  });

  it('marks required fields with asterisk, validates them and never shows optional/required copy', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);

    render(
      <StrictMode>
        <StorageConfigPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const dialog = await screen.findByRole('dialog');
    const fieldOf = (id: string) =>
      document.getElementById(id)?.closest('.ant-form-item') as HTMLElement;
    const hasRequiredMark = (id: string) =>
      fieldOf(id).querySelector('.ant-form-item-required') !== null;

    // local storage: name, type, max file size and path are mandatory
    await waitFor(() => {
      ['name', 'storageType', 'maxFileSize', 'basePath'].forEach((id) => {
        expect(hasRequiredMark(id)).toBe(true);
      });
    });
    expect(dialog).not.toHaveTextContent(/可选|必填/);

    // switch to S3: endpoint/bucket are mandatory, keys may be empty
    const s3Option = await within(dialog).findByText('S3 / MinIO');
    fireEvent.click(s3Option.closest('label') as HTMLElement);
    await waitFor(() => {
      expect(hasRequiredMark('endpoint')).toBe(true);
      expect(hasRequiredMark('bucket')).toBe(true);
      expect(hasRequiredMark('accessKey')).toBe(false);
      expect(hasRequiredMark('secretKey')).toBe(false);
      expect(hasRequiredMark('basePath')).toBe(false);
      expect(hasRequiredMark('region')).toBe(false);
    });
    expect(dialog).not.toHaveTextContent(/可选|必填/);

    // submitting empty required fields shows validation errors; empty keys are valid
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(await screen.findByText('请输入接入点')).toBeInTheDocument();
    expect(await screen.findByText('请输入存储桶')).toBeInTheDocument();
    expect(screen.queryByText('请输入 Access Key')).not.toBeInTheDocument();
    expect(screen.queryByText('请输入 Secret Key')).not.toBeInTheDocument();
    expect(apiMocks.createResourceApi).not.toHaveBeenCalled();
  });

  it('allows S3 credentials to be empty and submits empty strings', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);
    apiMocks.createResourceApi.mockResolvedValue({ id: 3 });

    render(
      <StrictMode>
        <StorageConfigPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(document.getElementById('name') as HTMLInputElement, {
      target: { value: 'S3 备份' },
    });
    const s3Option = await within(dialog).findByText('S3 / MinIO');
    fireEvent.click(s3Option.closest('label') as HTMLElement);
    fireEvent.change(document.getElementById('endpoint') as HTMLInputElement, {
      target: { value: 's3.example.com' },
    });
    fireEvent.change(document.getElementById('bucket') as HTMLInputElement, {
      target: { value: 'backup' },
    });
    expect(document.getElementById('accessKey')).toHaveValue('');
    expect(document.getElementById('secretKey')).toHaveValue('');

    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() =>
      expect(apiMocks.createResourceApi).toHaveBeenCalledWith(
        '/system/storage-configs',
        expect.objectContaining({
          storageType: 's3',
          accessKey: '',
          secretKey: '',
        }),
      ),
    );
  });

  it('shows path-style access as a switch setting row with a hover tooltip under the S3 field', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);

    render(
      <StrictMode>
        <StorageConfigPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const dialog = await screen.findByRole('dialog');
    // `findByText`, not `getByText`: the dialog shell mounts before the form
    // controls inside it, so a synchronous query flakes when the machine is
    // loaded (it did, once, in a full-suite run).
    const s3Option = await within(dialog).findByText('S3 / MinIO');
    fireEvent.click(s3Option.closest('label') as HTMLElement);

    const pathStyleRow = await waitFor(() => {
      const row = within(dialog)
        .getByText('路径风格访问', { selector: '.switch-setting-title' })
        .closest('.switch-setting-row') as HTMLElement;
      expect(row).not.toBeNull();
      return row;
    });
    expect(within(pathStyleRow).queryByRole('button', { name: '字段说明' })).toBeNull();
    expect(pathStyleRow.querySelector('.switch-setting-description')?.textContent).toBe(
      '使用 /bucket/key 形式访问',
    );
    expect(within(pathStyleRow).getByRole('switch')).toBeChecked();
    // MinIO 建议只在帮助图标的悬浮提示里出现。
    expect(screen.queryByText('MinIO 等兼容 S3 的存储建议开启')).not.toBeInTheDocument();
    fireEvent.mouseEnter(within(pathStyleRow).getByLabelText('MinIO 等兼容 S3 的存储建议开启'));
    expect(await screen.findByRole('tooltip')).toHaveTextContent(
      'MinIO 等兼容 S3 的存储建议开启',
    );
  });
});

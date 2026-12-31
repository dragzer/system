import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  getMailStatusApi: vi.fn(),
  navigate: vi.fn(),
  hasAccessByCodes: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  getMailStatusApi: mocks.getMailStatusApi,
}));

vi.mock('@/stores/access', () => ({
  hasAccessByCodes: mocks.hasAccessByCodes,
}));

vi.mock('react-router-dom', () => ({
  useNavigate: () => mocks.navigate,
}));

import { MAIL_CONFIG_URL, useMailGuard } from './useMailGuard';

function Probe() {
  const [ran, setRan] = useState(false);
  const { request, modal } = useMailGuard({ action: 'invite' });
  return (
    <>
      <button type="button" onClick={() => request(() => setRan(true))}>
        guarded
      </button>
      {ran ? <p>action ran</p> : null}
      {modal}
    </>
  );
}

describe('useMailGuard', () => {
  beforeEach(() => {
    sessionStorage.clear();
    mocks.navigate.mockReset();
    mocks.getMailStatusApi.mockReset();
    mocks.hasAccessByCodes.mockReset().mockReturnValue(true);
  });
  afterEach(cleanup);

  it('runs the action directly when mail is configured', async () => {
    mocks.getMailStatusApi.mockResolvedValue({ configured: true });
    render(<Probe />);

    fireEvent.click(screen.getByRole('button', { name: 'guarded' }));
    expect(await screen.findByText('action ran')).toBeInTheDocument();
    expect(screen.queryByText('邮件服务暂不可用')).toBeNull();
  });

  it('opens the guide without scheduling a resume when mail is unconfigured', async () => {
    mocks.getMailStatusApi.mockResolvedValue({ configured: false });
    render(<Probe />);

    fireEvent.click(screen.getByRole('button', { name: 'guarded' }));
    expect(await screen.findByText('邮件服务暂不可用')).toBeInTheDocument();
    expect(screen.getByText('配置完成后请返回并重新发起当前操作。')).toBeInTheDocument();
    expect(sessionStorage.length).toBe(0);
  });

  it('deep-links to mail config for users who can configure', async () => {
    mocks.getMailStatusApi.mockResolvedValue({ configured: false });
    render(<Probe />);

    fireEvent.click(screen.getByRole('button', { name: 'guarded' }));
    fireEvent.click(await screen.findByRole('button', { name: '去配置邮件' }));
    expect(mocks.navigate).toHaveBeenCalledWith(MAIL_CONFIG_URL);
    // Menu route path, not component path, and no `create` flag: the operator
    // picks how to make mail usable; saving config never redirects back.
    expect(MAIL_CONFIG_URL).toBe('/platform/config?tab=mail');
  });

  it('does not navigate for users without configure permission', async () => {
    mocks.getMailStatusApi.mockResolvedValue({ configured: false });
    mocks.hasAccessByCodes.mockReturnValue(false);
    render(<Probe />);

    fireEvent.click(screen.getByRole('button', { name: 'guarded' }));
    expect(await screen.findByText('邮件服务暂不可用')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /确\s*定/ }));
    expect(mocks.navigate).not.toHaveBeenCalled();
  });
});

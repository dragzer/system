import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  getSmsStatusApi: vi.fn(),
  navigate: vi.fn(),
  hasAccessByCodes: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  getSmsStatusApi: mocks.getSmsStatusApi,
}));

vi.mock('@/stores/access', () => ({
  hasAccessByCodes: mocks.hasAccessByCodes,
}));

vi.mock('react-router-dom', () => ({
  useNavigate: () => mocks.navigate,
}));

import { SMS_CONFIG_URL, useSmsGuard } from './useSmsGuard';

function Probe() {
  const [ran, setRan] = useState(false);
  const { request, modal } = useSmsGuard({ action: 'sendTest' });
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

describe('useSmsGuard', () => {
  beforeEach(() => {
    sessionStorage.clear();
    mocks.navigate.mockReset();
    mocks.getSmsStatusApi.mockReset();
    mocks.hasAccessByCodes.mockReset().mockReturnValue(true);
  });
  afterEach(cleanup);

  it('runs the action directly when SMS is configured', async () => {
    mocks.getSmsStatusApi.mockResolvedValue({ configured: true });
    render(<Probe />);

    fireEvent.click(screen.getByRole('button', { name: 'guarded' }));
    expect(await screen.findByText('action ran')).toBeInTheDocument();
    expect(screen.queryByText('短信服务暂不可用')).toBeNull();
  });

  it('opens the guide without scheduling a resume when SMS is unconfigured', async () => {
    mocks.getSmsStatusApi.mockResolvedValue({ configured: false });
    render(<Probe />);

    fireEvent.click(screen.getByRole('button', { name: 'guarded' }));
    expect(await screen.findByText('短信服务暂不可用')).toBeInTheDocument();
    expect(screen.getByText('配置完成后请返回并重新发起当前操作。')).toBeInTheDocument();
    expect(sessionStorage.length).toBe(0);
  });

  it('deep-links to sms config for users who can configure', async () => {
    mocks.getSmsStatusApi.mockResolvedValue({ configured: false });
    render(<Probe />);

    fireEvent.click(screen.getByRole('button', { name: 'guarded' }));
    fireEvent.click(await screen.findByRole('button', { name: '去配置短信' }));
    expect(mocks.navigate).toHaveBeenCalledWith(SMS_CONFIG_URL);
    expect(SMS_CONFIG_URL).toBe('/platform/config?tab=sms');
  });

  it('does not navigate for users without configure permission', async () => {
    mocks.getSmsStatusApi.mockResolvedValue({ configured: false });
    mocks.hasAccessByCodes.mockReturnValue(false);
    render(<Probe />);

    fireEvent.click(screen.getByRole('button', { name: 'guarded' }));
    expect(await screen.findByText('短信服务暂不可用')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /确\s*定/ }));
    expect(mocks.navigate).not.toHaveBeenCalled();
  });
});

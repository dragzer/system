import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { ConnectionTestResult } from '@/api/system';
import { useConnectionTest } from './ConnectionTestDialog';

const KEY = 'system.settings.storage';

function Probe({ probe }: { probe: () => Promise<ConnectionTestResult> }) {
  const { runConnectionTest, contextHolder } = useConnectionTest(KEY);
  return (
    <>
      <button type="button" onClick={() => void runConnectionTest(probe)}>
        test connection
      </button>
      {contextHolder}
    </>
  );
}

/** Manual deferred promise so tests control when the probe resolves. */
function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const okResult: ConnectionTestResult = {
  ok: true,
  checks: [{ key: 'reachability', ok: true, detail: '' }],
};

const failResult: ConnectionTestResult = {
  ok: false,
  checks: [
    { key: 'credentials', ok: true, detail: '' },
    { key: 'write', ok: false, detail: 'bucket acl denies put_object' },
    { key: 'reachability', ok: true, detail: '' },
  ],
};

describe('useConnectionTest', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
  });
  afterEach(cleanup);

  it('opens in the testing state and updates to success in place', async () => {
    const d = deferred<ConnectionTestResult>();
    render(<Probe probe={() => d.promise} />);

    fireEvent.click(screen.getByRole('button', { name: 'test connection' }));
    expect(await screen.findByText('正在测试连接…')).toBeInTheDocument();

    d.resolve(okResult);
    expect(await screen.findByText('连接测试通过')).toBeInTheDocument();
    // The testing heading is replaced, not accumulated.
    expect(screen.queryByText('正在测试连接…')).not.toBeInTheDocument();
  });

  it('shows the failed check detail instead of the generic hint', async () => {
    render(<Probe probe={() => Promise.resolve(failResult)} />);

    fireEvent.click(screen.getByRole('button', { name: 'test connection' }));
    expect(await screen.findByText('连接测试未通过')).toBeInTheDocument();
    // The first failed check carries the actionable detail.
    expect(await screen.findByText('bucket acl denies put_object')).toBeInTheDocument();
  });

  it('falls back to ok on a result without checks', async () => {
    render(
      <Probe probe={() => Promise.resolve({ ok: true } as ConnectionTestResult)} />,
    );
    fireEvent.click(screen.getByRole('button', { name: 'test connection' }));
    expect(await screen.findByText('连接测试通过')).toBeInTheDocument();
  });

  it('resolves out of the loading state when the probe rejects', async () => {
    render(<Probe probe={() => Promise.reject(new Error('boom'))} />);
    fireEvent.click(screen.getByRole('button', { name: 'test connection' }));
    expect(await screen.findByText('连接测试未通过')).toBeInTheDocument();
  });

  it('skips the update when the dialog is closed before the probe resolves', async () => {
    const d = deferred<ConnectionTestResult>();
    render(<Probe probe={() => d.promise} />);

    fireEvent.click(screen.getByRole('button', { name: 'test connection' }));
    expect(await screen.findByText('正在测试连接…')).toBeInTheDocument();

    // Close the dialog while the probe is still in flight.
    fireEvent.click(await screen.findByRole('button', { name: '知道了' }));
    d.resolve(okResult);
    await vi.waitFor(
      () => {
        expect(screen.queryByText('连接测试通过')).not.toBeInTheDocument();
      },
      { timeout: 1500 },
    );
  });
});

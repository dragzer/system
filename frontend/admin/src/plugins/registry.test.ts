import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  headerWidgetFor,
  listBanners,
  pluginUI,
  startPluginSession,
  stopPluginSession,
  syncPluginSession,
  widgetActionFor,
  widgetAvailable,
  type PluginUI,
} from './registry';
import { usePluginsStore } from '@/stores/plugins';

// The clean core host ships no plugin contributions; the build CLI appends
// plugin entries to `pluginUI` during assembly. Tests inject a stub entry so
// the shell's enablement gate is covered in both builds.
const stub: PluginUI = {
  id: 'stub',
  headerWidgets: { notification: () => null },
  widgetActions: { notification: () => undefined },
  listBanners: [() => null],
  onSessionStart: vi.fn(),
  onSessionStop: vi.fn(),
};

describe('plugin registry enablement gate', () => {
  beforeEach(() => {
    pluginUI.push(stub);
    stopPluginSession();
    usePluginsStore.setState({ enabled: [], loaded: true });
    vi.mocked(stub.onSessionStart!).mockClear();
    vi.mocked(stub.onSessionStop!).mockClear();
  });

  afterEach(() => {
    stopPluginSession();
    const index = pluginUI.indexOf(stub);
    if (index >= 0) pluginUI.splice(index, 1);
  });

  it('hides stub contributions while the plugin is disabled', () => {
    expect(headerWidgetFor('notification')).toBeNull();
    expect(widgetActionFor('notification')).toBeNull();
    expect(widgetAvailable('notification')).toBe(false);
    expect(listBanners()).toEqual([]);
  });

  it('exposes stub contributions once the plugin is enabled', () => {
    usePluginsStore.setState({ enabled: ['stub'] });
    expect(headerWidgetFor('notification')).not.toBeNull();
    expect(typeof widgetActionFor('notification')).toBe('function');
    expect(widgetAvailable('notification')).toBe(true);
    expect(listBanners().length).toBe(1);
  });

  it('starts and stops plugin sessions when enablement flips', () => {
    startPluginSession();
    expect(stub.onSessionStart).not.toHaveBeenCalled();

    usePluginsStore.setState({ enabled: ['stub'] });
    syncPluginSession();
    expect(stub.onSessionStart).toHaveBeenCalledTimes(1);
    expect(stub.onSessionStop).not.toHaveBeenCalled();

    // Repeated syncs must not restart a live session.
    syncPluginSession();
    expect(stub.onSessionStart).toHaveBeenCalledTimes(1);

    usePluginsStore.setState({ enabled: [] });
    syncPluginSession();
    expect(stub.onSessionStop).toHaveBeenCalledTimes(1);

    stopPluginSession();
    expect(stub.onSessionStop).toHaveBeenCalledTimes(2);
  });
});

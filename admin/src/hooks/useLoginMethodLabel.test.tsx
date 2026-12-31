import { cleanup, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  authProviderCatalogApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  authProviderCatalogApi: mocks.authProviderCatalogApi,
}));

import type { AuthProviderCatalogItem } from '@/api/system';
import {
  formatLoginMethod,
  loginMethodOptions,
  useLoginMethodLabel,
  useLoginMethodOptions,
} from './useLoginMethodLabel';

/** Deterministic t() so assertions check which key was translated. */
const t = (key: string) => `#${key}#`;

function item(partial: Partial<AuthProviderCatalogItem>): AuthProviderCatalogItem {
  return {
    providerType: 'google',
    userType: 'admin',
    labelKey: 'catalog.google.label',
    iconKey: 'google',
    singleInstance: false,
    defaults: {
      authorizeUrl: '',
      tokenUrl: '',
      userInfoUrl: '',
    },
    ...partial,
  } as AuthProviderCatalogItem;
}

describe('formatLoginMethod', () => {
  it('renders a dash for empty or blank methods', () => {
    expect(formatLoginMethod('', [], t)).toBe('—');
    expect(formatLoginMethod('   ', [], t)).toBe('—');
    expect(formatLoginMethod(null, [], t)).toBe('—');
    expect(formatLoginMethod(undefined, [], t)).toBe('—');
  });

  it('translates the password method', () => {
    expect(formatLoginMethod('password', [], t)).toBe(
      '#system.security.loginMethodPassword#',
    );
  });

  it('prefers the catalog labelKey for oauth methods', () => {
    const catalog = [item({ providerType: 'google', labelKey: 'catalog.google.label' })];
    expect(formatLoginMethod('oauth:google', catalog, t)).toBe('#catalog.google.label#');
  });

  it('falls back to the static provider type label', () => {
    expect(formatLoginMethod('oauth:wecom', [], t)).toBe(
      '#system.settings.authProvider.typeWecom#',
    );
  });

  it('returns the provider type for unknown provider encodings', () => {
    // providerLabelKey falls back to the bare type when nothing is labelled.
    expect(formatLoginMethod('oauth:acme', [], t)).toBe('acme');
  });

  it('passes unknown encodings through untouched', () => {
    expect(formatLoginMethod('sms', [], t)).toBe('sms');
  });
});

describe('loginMethodOptions', () => {
  it('lists the historical provider types when the catalog is empty', () => {
    const options = loginMethodOptions([], t);
    expect(options[0]).toEqual({
      label: '#system.security.loginMethodPassword#',
      value: 'password',
    });
    const oauth = options.slice(1);
    expect(oauth.map((option) => option.value)).toEqual([
      'oauth:apple',
      'oauth:dingtalk',
      'oauth:feishu',
      'oauth:github',
      'oauth:gitlab',
      'oauth:google',
      'oauth:wechat',
      'oauth:wecom',
    ]);
  });

  it('uses the enabled catalog instead of the historical list', () => {
    const catalog = [
      item({ providerType: 'google', labelKey: 'catalog.google.label' }),
      item({ providerType: 'wecom', labelKey: '' }),
    ];
    const options = loginMethodOptions(catalog, t);
    expect(options).toEqual([
      { label: '#system.security.loginMethodPassword#', value: 'password' },
      { label: '#catalog.google.label#', value: 'oauth:google' },
      // Empty labelKey falls back to the static map, then the raw type.
      { label: '#system.settings.authProvider.typeWecom#', value: 'oauth:wecom' },
    ]);
  });
});

describe('useLoginMethodLabel / useLoginMethodOptions hooks', () => {
  afterEach(() => {
    cleanup();
    mocks.authProviderCatalogApi.mockReset();
  });

  it('labels through the fetched catalog', async () => {
    mocks.authProviderCatalogApi.mockResolvedValue([
      // The labelKey is absent from the bundles, so i18n echoes it back —
      // proving the catalog entry was consulted for the lookup.
      item({ providerType: 'google', labelKey: 'catalog.google.label' }),
    ]);
    const { result } = renderHook(() => useLoginMethodLabel());
    await vi.waitFor(() => {
      expect(result.current('oauth:google')).toBe('catalog.google.label');
    });
  });

  it('options reflect the fetched catalog', async () => {
    mocks.authProviderCatalogApi.mockResolvedValue([
      item({ providerType: 'google', labelKey: 'catalog.google.label' }),
    ]);
    const { result } = renderHook(() => useLoginMethodOptions());
    await vi.waitFor(() => {
      expect(result.current.map((option) => option.value)).toEqual([
        'password',
        'oauth:google',
      ]);
    });
  });
});

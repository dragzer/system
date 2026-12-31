import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import i18n from '@/i18n';
import { AccountSurfaceTags, accountSurfaces } from './AccountSurfaceTags';

describe('AccountSurfaceTags', () => {
  afterEach(async () => {
    cleanup();
    await i18n.changeLanguage('zh-CN');
  });

  it('expands stored userType values into surfaces', () => {
    expect(accountSurfaces('both')).toEqual(['admin', 'member']);
    expect(accountSurfaces('admin')).toEqual(['admin']);
    expect(accountSurfaces('member')).toEqual(['member']);
    expect(accountSurfaces('')).toEqual([]);
  });

  it('shows one short-name tag per surface with an AntD Tooltip of full names in Chinese', async () => {
    await i18n.changeLanguage('zh-CN');
    const { container } = render(<AccountSurfaceTags value="both" />);

    const admin = screen.getByText('用户');
    const member = screen.getByText('会员');
    expect(admin.tagName).toBe('SPAN');
    expect(admin.classList.contains('ant-tag')).toBe(true);
    expect(admin.getAttribute('title')).toBeNull();
    expect(member.classList.contains('ant-tag')).toBe(true);
    expect(member.getAttribute('title')).toBeNull();
    expect(screen.queryByText('平台用户')).toBeNull();
    expect(screen.queryByText('平台会员')).toBeNull();

    fireEvent.mouseEnter(container.querySelector('.list-tag-cell')!);
    expect(await screen.findByText('平台用户、平台会员')).toBeTruthy();
  });

  it('uses short English names with an AntD Tooltip of the full name', async () => {
    await i18n.changeLanguage('en-US');
    const { container } = render(<AccountSurfaceTags value="admin" />);

    const tag = screen.getByText('User');
    expect(tag.classList.contains('ant-tag')).toBe(true);
    expect(tag.getAttribute('title')).toBeNull();
    expect(screen.queryByText('Member')).toBeNull();

    fireEvent.mouseEnter(container.querySelector('.list-tag-cell')!);
    expect(await screen.findByText('Platform user')).toBeTruthy();
  });

  it('renders an empty placeholder when no surface is stored', () => {
    render(<AccountSurfaceTags value="" />);
    expect(screen.getByText('—')).toBeTruthy();
  });
});

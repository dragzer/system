import { describe, expect, it } from 'vitest';
import {
  asciiCredentialError,
  emailError,
  maskMobile,
  mobileError,
  passwordError,
  stripAsciiCredential,
  usernameError,
} from './user-validation';

describe('user validation', () => {
  it('checks username length before format, one message at a time', () => {
    expect(usernameError('admin1')).toBeUndefined();
    expect(usernameError('user_name')).toBeUndefined();
    expect(usernameError('ab')).toMatch(/4-64/);
    expect(usernameError('1admin')).toMatch(/字母开头|start with a letter/i);
    expect(usernameError('admin-name')).toMatch(/字母|letters/i);
    expect(usernameError('admin.name')).toBeDefined();
    expect(usernameError('管理员')).toBeDefined();
    expect(usernameError('admin 1')).toBeDefined();
    expect(usernameError(`a${'x'.repeat(64)}`)).toMatch(/4-64/);
  });

  it('strips non-ASCII characters from credential input', () => {
    expect(stripAsciiCredential('admin用户')).toBe('admin');
    expect(stripAsciiCredential('P@ssw0rd!')).toBe('P@ssw0rd!');
    expect(asciiCredentialError('admin')).toBeUndefined();
    expect(asciiCredentialError('用户')).toBeDefined();
  });

  it('enforces the password length and character classes', () => {
    expect(passwordError('Aa1!abcd', 8)).toBeUndefined();
    expect(passwordError('abcdefg1', 8)).toBeDefined();
    expect(passwordError('Aa1!abc', 8)).toBeDefined();
    expect(passwordError('Aa1!abcdef', 8)).toBeDefined();
    expect(passwordError('Aa1!111111', 8)).toBeDefined();
    expect(passwordError('Example1!x', 8, 'example')).toBeUndefined();
    expect(passwordError(`Aa1!${'x'.repeat(61)}`, 8)).toBeDefined();
    expect(passwordError('密码Aa1!abcd', 8)).toBeDefined();
  });

  it('accepts optional contact fields and rejects invalid values', () => {
    expect(emailError()).toBeUndefined();
    expect(emailError('admin@example.com')).toBeUndefined();
    expect(emailError('Admin <admin@example.com>')).toBeDefined();
    expect(mobileError()).toBeUndefined();
    expect(mobileError('13800138000')).toBeUndefined();
    expect(mobileError('12800138000')).toBeDefined();
  });

  it('validates mainland and international mobile numbers with libphonenumber', () => {
    for (const value of [
      '13800138000',
      '+86 138-0013-8000',
      '008613800138000',
      '+14155552671',
      '+1 (415) 555-2671',
      '+442079460958',
      '+819012345678',
    ]) {
      expect(mobileError(value), value).toBeUndefined();
    }
    for (const value of [
      '12800138000',
      '1380013800',
      '12345',
      '+8612800138000',
      '+1234567',
      '+14155552671abc',
      '+86 12345',
    ]) {
      expect(mobileError(value), value).toBeDefined();
    }
  });

  it('masks mainland and international mobile numbers', () => {
    expect(maskMobile('13800138000')).toBe('138****8000');
    expect(maskMobile('+8613800138000')).toBe('138****8000');
    expect(maskMobile('+14155552671')).toBe('+1****2671');
    expect(maskMobile('+442079460958')).toBe('+44****0958');
  });
});

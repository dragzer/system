import { parsePhoneNumberFromString } from 'libphonenumber-js';
import i18n from '@/i18n';

const mainlandMobilePattern = /^1[3-9]\d{9}$/;
const mobileInputPattern = /^\+?[\d\s\-().]+$/;
/** Numbers without a country code are interpreted as mainland China numbers. */
const defaultMobileCountry = 'CN';
const emailPattern = /^[^\s@<>()[\],:;\\"]+@[^\s@<>()[\],:;\\"]+\.[^\s@<>()[\],:;\\"]+$/;
const usernameFormatPattern = /^[A-Za-z][A-Za-z0-9_]*$/;
/** Printable ASCII except space — letters, digits, common punctuation (login/signup credentials). */
const asciiCredentialPattern = /^[\x21-\x7E]*$/;

export function stripAsciiCredential(value: string): string {
  return Array.from(value)
    .filter((char) => {
      const code = char.codePointAt(0)!;
      return code >= 0x21 && code <= 0x7e;
    })
    .join('');
}

export function asciiCredentialFromInput(event: { target: { value: string } }): string {
  return stripAsciiCredential(event.target.value);
}

export function asciiCredentialError(value?: string): string | undefined {
  if (!value) return undefined;
  return asciiCredentialPattern.test(value) ? undefined : i18n.t('validation.asciiOnly');
}

export function usernameError(value?: string): string | undefined {
  if (!value) return undefined;
  const length = Array.from(value).length;
  if (length < 4 || length > 64) return i18n.t('validation.usernameLength');
  if (!usernameFormatPattern.test(value)) return i18n.t('validation.usernameFormat');
  return undefined;
}

export function passwordError(value: string, minLength: number, _username?: string): string | undefined {
  if (value && !asciiCredentialPattern.test(value)) return i18n.t('validation.asciiOnly');
  const characterLength = Array.from(value).length;
  if (characterLength < minLength || characterLength > 64) return i18n.t('validation.passwordLength', { min: minLength });
  if (hasSequentialOrRepeatedRun(value, 6)) return i18n.t('validation.passwordSequence');
  const classes = [/[A-Z]/, /[a-z]/, /\d/, /[!-/:-@[-`{-~]/].filter((pattern) => pattern.test(value)).length;
  return classes >= 3 ? undefined : i18n.t('validation.passwordClasses');
}

function hasSequentialOrRepeatedRun(value: string, minimum: number): boolean {
  const chars = Array.from(value.toLowerCase());
  for (let start = 0; start + minimum <= chars.length; start += 1) {
    let ascending = true; let descending = true; let repeated = true;
    for (let index = start + 1; index < start + minimum; index += 1) {
      const previous = chars[index - 1].codePointAt(0)!;
      const current = chars[index].codePointAt(0)!;
      ascending &&= current === previous + 1;
      descending &&= current === previous - 1;
      repeated &&= current === previous;
    }
    if (ascending || descending || repeated) return true;
  }
  return false;
}

export function emailError(value?: string): string | undefined {
  return !value || (value.length <= 255 && emailPattern.test(value)) ? undefined : i18n.t('validation.email');
}

export function mobileError(value?: string): string | undefined {
  if (!value) return undefined;
  const trimmed = value.trim();
  if (!mobileInputPattern.test(trimmed)) return i18n.t('validation.mobile');
  const parsed = parsePhoneNumberFromString(trimmed, defaultMobileCountry);
  if (!parsed?.isValid()) return i18n.t('validation.mobile');
  // libphonenumber-js metadata is looser for CN than the Go library; pin the
  // 11-digit 1[3-9] rule so both ends accept exactly the same mainland numbers.
  if (parsed.country === 'CN' && !mainlandMobilePattern.test(parsed.nationalNumber)) {
    return i18n.t('validation.mobile');
  }
  return undefined;
}

/** Mask a mobile number while keeping its country calling code and last 4 digits. */
export function maskMobile(value: string): string {
  const parsed = parsePhoneNumberFromString(value.trim(), defaultMobileCountry);
  if (parsed?.country === 'CN' && parsed.nationalNumber.length >= 7) {
    return `${parsed.nationalNumber.slice(0, 3)}****${parsed.nationalNumber.slice(-4)}`;
  }
  if (parsed?.countryCallingCode) {
    return `+${parsed.countryCallingCode}****${parsed.nationalNumber.slice(-4)}`;
  }
  if (value.length < 7) return value;
  return `${value.slice(0, 3)}****${value.slice(-4)}`;
}

export function formValidator(check: (value?: string) => string | undefined) {
  return (_: unknown, value?: string) => {
    const message = check(value);
    return message ? Promise.reject(new Error(message)) : Promise.resolve();
  };
}

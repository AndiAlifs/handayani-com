/**
 * The sign-up form's rules, kept identical to the gateway's
 * (core/handlers/publicleads.go: validateLeadInput). The gateway is the one
 * that enforces them; checking here first means a visitor sees the problem
 * next to the field, in their language, instead of after a round trip.
 */

/** Matches leadNameMax in the gateway. */
export const LEAD_NAME_MAX = 60;

/** Letters in any script, spaces, and the punctuation real names use. No
 *  digits, slashes or colons: the name goes into the WhatsApp greeting. */
const NAME_PATTERN = /^[\p{L}\p{M} .,'\-]+$/u;

/** An Indonesian mobile number after normalising: 62, 8, then 7–11 digits. */
const PHONE_PATTERN = /^628[0-9]{7,11}$/;

/** Collapses runs of whitespace, as the gateway does before storing. */
export function cleanLeadName(name: string): string {
  return (name ?? '').trim().split(/\s+/).filter(Boolean).join(' ');
}

/** The translation key for what is wrong with a name, or '' when it is fine. */
export function leadNameError(name: string): string {
  const clean = cleanLeadName(name);
  const length = [...clean].length;
  if (length === 0) return 'SIGNUP.ERR_NAME_REQUIRED';
  if (length < 2) return 'SIGNUP.ERR_NAME_SHORT';
  if (length > LEAD_NAME_MAX) return 'SIGNUP.ERR_NAME_LONG';
  if (!NAME_PATTERN.test(clean)) return 'SIGNUP.ERR_NAME_CHARS';
  return '';
}

/** Mirrors the gateway's normalizeWhatsApp: digits only, a leading 00 or 0
 *  replaced, 62 added when missing, and the trunk zero of "+62 0812…"
 *  dropped. */
export function normalizeLeadPhone(raw: string): string {
  let digits = (raw ?? '').replace(/[^0-9]/g, '');
  if (digits.startsWith('00')) digits = digits.slice(2);
  if (!digits.startsWith('62')) {
    digits = '62' + (digits.startsWith('0') ? digits.slice(1) : digits);
  }
  return digits.startsWith('620') ? '62' + digits.slice(3) : digits;
}

/** The translation key for what is wrong with a number, or '' when it is fine. */
export function leadPhoneError(raw: string): string {
  if (!(raw ?? '').replace(/[^0-9]/g, '')) return 'SIGNUP.ERR_PHONE_REQUIRED';
  if (!PHONE_PATTERN.test(normalizeLeadPhone(raw))) return 'SIGNUP.ERR_PHONE_INVALID';
  return '';
}

/** A normalised number the way Indonesians write it back: 0812 3456 7890. */
export function displayLeadPhone(raw: string): string {
  const local = '0' + normalizeLeadPhone(raw).slice(2);
  return local.replace(/^(\d{4})(\d{4})(\d+)$/, '$1 $2 $3');
}

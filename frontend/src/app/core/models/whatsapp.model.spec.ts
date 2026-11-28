import { MESSAGE_CONTEXTS, normalizePhoneQuery } from './whatsapp.model';

// Mirrors normalizePhoneQuery in the Go gateway: a live row from the event
// stream must be filtered exactly as the server filtered the page.
describe('normalizePhoneQuery', () => {
  it('keeps digits only', () => {
    expect(normalizePhoneQuery('+62 812-3456')).toBe('628123456');
  });

  it('turns a local leading zero into the 62 country code', () => {
    expect(normalizePhoneQuery('0812 3456')).toBe('628123456');
  });

  it('leaves a fragment without a leading zero alone', () => {
    expect(normalizePhoneQuery('3456')).toBe('3456');
  });

  it('is empty for empty or missing input', () => {
    expect(normalizePhoneQuery('')).toBe('');
    expect(normalizePhoneQuery(undefined as unknown as string)).toBe('');
    expect(normalizePhoneQuery('abc')).toBe('');
  });
});

describe('MESSAGE_CONTEXTS', () => {
  it('lists the website lead greeting separately from the student welcome', () => {
    expect(MESSAGE_CONTEXTS).toContain('lead_welcome');
    expect(MESSAGE_CONTEXTS).toContain('welcome');
  });
});

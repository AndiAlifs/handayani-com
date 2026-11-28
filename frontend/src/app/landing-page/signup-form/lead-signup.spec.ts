import {
  cleanLeadName,
  displayLeadPhone,
  leadNameError,
  leadPhoneError,
  normalizeLeadPhone,
  LEAD_NAME_MAX,
} from './lead-signup';

// The same cases as TestValidateLeadInput in core/handlers/publicleads_test.go,
// so the form never accepts what the gateway rejects or the other way round.
describe('lead sign-up rules', () => {
  it('cleans and accepts real names', () => {
    expect(cleanLeadName('  Budi   Santoso ')).toBe('Budi Santoso');
    expect(leadNameError('Budi Santoso')).toBe('');
    expect(leadNameError("Siti Nur'aini")).toBe('');
    expect(leadNameError('Ni Made Ayu-Dewi')).toBe('');
  });

  it('rejects empty, short, long and non-name input', () => {
    expect(leadNameError('')).toBe('SIGNUP.ERR_NAME_REQUIRED');
    expect(leadNameError('   ')).toBe('SIGNUP.ERR_NAME_REQUIRED');
    expect(leadNameError('A')).toBe('SIGNUP.ERR_NAME_SHORT');
    expect(leadNameError('a'.repeat(LEAD_NAME_MAX + 1))).toBe('SIGNUP.ERR_NAME_LONG');
    expect(leadNameError('Budi 123')).toBe('SIGNUP.ERR_NAME_CHARS');
    expect(leadNameError('promo http://spam.example')).toBe('SIGNUP.ERR_NAME_CHARS');
  });

  it('normalises numbers like the gateway', () => {
    expect(normalizeLeadPhone('0812-3456-7890')).toBe('6281234567890');
    expect(normalizeLeadPhone('+62 812 3456 7890')).toBe('6281234567890');
    expect(normalizeLeadPhone('0062 812 3456 7890')).toBe('6281234567890');
    expect(normalizeLeadPhone('812345678')).toBe('62812345678');
    expect(normalizeLeadPhone('+62 0812 3456 7890')).toBe('6281234567890');
  });

  it('accepts Indonesian mobiles and nothing else', () => {
    expect(leadPhoneError('0812 3456 7890')).toBe('');
    expect(leadPhoneError('')).toBe('SIGNUP.ERR_PHONE_REQUIRED');
    expect(leadPhoneError('abc')).toBe('SIGNUP.ERR_PHONE_REQUIRED');
    expect(leadPhoneError('0401 312 345')).toBe('SIGNUP.ERR_PHONE_INVALID');
    expect(leadPhoneError('0812345')).toBe('SIGNUP.ERR_PHONE_INVALID');
    expect(leadPhoneError('0812345678901234')).toBe('SIGNUP.ERR_PHONE_INVALID');
  });

  it('writes the number back in the local form', () => {
    expect(displayLeadPhone('+6281234567890')).toBe('0812 3456 7890');
  });

  // An unbound form field can hand these null; they must report "required",
  // not throw.
  it('treats a missing value as empty', () => {
    const nothing = null as unknown as string;
    expect(cleanLeadName(nothing)).toBe('');
    expect(leadNameError(nothing)).toBe('SIGNUP.ERR_NAME_REQUIRED');
    expect(normalizeLeadPhone(nothing)).toBe('62');
    expect(leadPhoneError(nothing)).toBe('SIGNUP.ERR_PHONE_REQUIRED');
  });
});

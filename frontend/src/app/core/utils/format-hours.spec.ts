import { formatHours } from './format-hours';

describe('formatHours', () => {
  // The actual reported bug: "6.5 dari 10 jam" read wrong to Indonesian
  // students, who write decimals with a comma.
  it('uses a comma for Indonesian', () => {
    expect(formatHours(6.5, 'id')).toBe('6,5');
    expect(formatHours(1.25, 'id')).toBe('1,25');
  });

  it('uses a point for English', () => {
    expect(formatHours(6.5, 'en')).toBe('6.5');
  });

  it('defaults to Indonesian for any other language', () => {
    expect(formatHours(6.5, '')).toBe('6,5');
  });

  it('drops a meaningless trailing zero', () => {
    expect(formatHours(10, 'id')).toBe('10');
    expect(formatHours(2.0, 'id')).toBe('2');
  });

  // Quota can legitimately be zero, and a blank where "0" belongs would read
  // as missing data rather than an exhausted balance.
  it('renders zero, not blank', () => {
    expect(formatHours(0, 'id')).toBe('0');
  });

  it('renders nothing for absent values', () => {
    expect(formatHours(null, 'id')).toBe('');
    expect(formatHours(undefined, 'id')).toBe('');
    expect(formatHours(NaN, 'id')).toBe('');
  });
});

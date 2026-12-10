import { BUSINESS_TIME_ZONE, BUSINESS_UTC_OFFSET, businessDayKey } from './business-time';

describe('business time (WITA)', () => {
  it('is Asia/Makassar, a fixed UTC+8', () => {
    expect(BUSINESS_TIME_ZONE).toBe('Asia/Makassar');
    expect(BUSINESS_UTC_OFFSET).toBe('+0800');
  });

  // Independent of the machine running the test: the instant is absolute.
  it('files an instant under its WITA calendar day', () => {
    // 00:30 WITA on the 10th is still 23:30 on the 9th in WIB and in UTC.
    expect(businessDayKey(new Date('2026-12-09T16:30:00Z'))).toBe('2026-12-10');
    expect(businessDayKey(new Date('2026-12-10T15:59:59Z'))).toBe('2026-12-10');
    expect(businessDayKey(new Date('2026-12-10T16:00:00Z'))).toBe('2026-12-11');
  });

  it('shows clock times in WITA whatever the browser zone', () => {
    const t = new Date('2026-12-10T08:07:00+08:00')
      .toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit', timeZone: BUSINESS_TIME_ZONE });
    expect(t.replace('.', ':')).toBe('08:07');
  });
});

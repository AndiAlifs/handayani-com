import { idDate, idDateTime } from './id-date';

describe('id-date', () => {
  it('writes a date with the Indonesian month name', () => {
    expect(idDate('2026-12-01')).toBe('1 Desember 2026');
  });

  it('writes date and time in WITA, without English month or AM/PM', () => {
    const s = idDateTime('2026-11-27T08:00:00+08:00');
    expect(s).toContain('27 Nov 2026');
    expect(s).toContain('08.00');
    expect(s).not.toMatch(/AM|PM/);
  });

  it('shows a dash for nothing and passes unreadable text through', () => {
    expect(idDate(null)).toBe('—');
    expect(idDateTime('bukan tanggal')).toBe('bukan tanggal');
  });
});

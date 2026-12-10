import { approvalLabel, attendanceTodayLabel } from './status-labels';

describe('status labels', () => {
  it('translates approval statuses and passes unknown values through', () => {
    expect(approvalLabel('approved')).toBe('Disetujui');
    expect(approvalLabel('pending')).toBe('Menunggu persetujuan');
    expect(approvalLabel('rejected')).toBe('Ditolak');
    expect(approvalLabel('something-new')).toBe('something-new');
    expect(approvalLabel(null)).toBe('');
  });

  it("labels today's attendance for the employee", () => {
    expect(attendanceTodayLabel('approved')).toBe('Hadir');
    expect(attendanceTodayLabel('pending')).toBe('Menunggu persetujuan manajer');
    expect(attendanceTodayLabel('rejected')).toBe('Ditolak manajer');
    expect(attendanceTodayLabel(undefined)).toBe('');
  });
});

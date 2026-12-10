/**
 * Display labels for status values the gateway sends in English. The values
 * themselves stay as they are (the database check constraints and the code
 * compare against them); only what staff read on screen is Indonesian.
 * An unknown value is shown as-is rather than hidden.
 */

/** Leave requests and attendance approvals: approved | pending | rejected. */
const APPROVAL_LABELS: Record<string, string> = {
  approved: 'Disetujui',
  pending: 'Menunggu persetujuan',
  rejected: 'Ditolak',
};

export function approvalLabel(status: string | null | undefined): string {
  if (!status) return '';
  return APPROVAL_LABELS[status] ?? status;
}

/** Today's attendance record, as the employee sees it on Absensi. */
const ATTENDANCE_TODAY_LABELS: Record<string, string> = {
  approved: 'Hadir',
  pending: 'Menunggu persetujuan manajer',
  rejected: 'Ditolak manajer',
};

export function attendanceTodayLabel(status: string | null | undefined): string {
  if (!status) return '';
  return ATTENDANCE_TODAY_LABELS[status] ?? status;
}

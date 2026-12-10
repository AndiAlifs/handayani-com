import { BUSINESS_TIME_ZONE } from './business-time';

/**
 * Dates for the Indonesian-only dashboard screens. Angular's DatePipe has no
 * 'id' locale data registered (see format-hours.ts), so a format like
 * 'dd MMM yyyy' or 'short' printed English ("01 Dec 2026", "11/27/26, 8:00 AM").
 * The browser's Intl does Indonesian without extra bundle weight.
 */

function toDate(value: Date | string | null | undefined): Date | null {
  if (!value) return null;
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? null : d;
}

/** "1 Desember 2026". */
export function idDate(value: Date | string | null | undefined): string {
  const d = toDate(value);
  if (!d) return value ? String(value) : '—';
  return d.toLocaleDateString('id-ID', {
    day: 'numeric', month: 'long', year: 'numeric', timeZone: BUSINESS_TIME_ZONE,
  });
}

/** "27 Nov 2026, 08.00" — date and time in the business time zone. */
export function idDateTime(value: Date | string | null | undefined): string {
  const d = toDate(value);
  if (!d) return value ? String(value) : '—';
  return d.toLocaleString('id-ID', {
    day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit',
    timeZone: BUSINESS_TIME_ZONE,
  });
}

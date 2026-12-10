/**
 * The school's own timezone. The gateway's database session, every wall-clock
 * rule (late clock-ins, lesson slots, quiet hours) and the datetime-local
 * forms all work in WITA, so times are shown in it too.
 *
 * Formatting in the browser's zone instead showed a staff laptop set to WIB
 * (UTC+7, common here) every clock-in an hour early, and a browser west of
 * WITA showed date-only values (leave days, sent as midnight WITA) a day early.
 */
export const BUSINESS_TIME_ZONE = 'Asia/Makassar';

/** The same zone as a fixed offset, the form Angular's DatePipe accepts.
 *  WITA has no daylight saving, so the offset never changes. */
export const BUSINESS_UTC_OFFSET = '+0800';

const DAY_KEY = new Intl.DateTimeFormat('en-CA', {
  timeZone: BUSINESS_TIME_ZONE, year: 'numeric', month: '2-digit', day: '2-digit',
});

/** The WITA calendar day of an instant, as 'YYYY-MM-DD' (what a date input
 *  holds). en-CA formats dates in exactly that order. */
export function businessDayKey(d: Date): string {
  return DAY_KEY.format(d);
}

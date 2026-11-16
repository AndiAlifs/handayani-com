import { CourseCategory } from '../models/course-category.model';
import { formatHours } from './format-hours';

/**
 * Courses are sold in meetings for every category. An hours-based category
 * ('jam', driving) converts those into the hours its students are charged
 * against, at the category's hours-per-meeting rate.
 *
 * Mirrors renderCourseDuration in core/handlers/courses.go, which writes the
 * stored `duration` text. Kept in step with it so the course table, the
 * course form and the murid quota prefill say what the landing page says.
 */

type UnitSource = Pick<CourseCategory, 'quotaUnit' | 'hoursPerMeeting'> | undefined;

/** Hours one meeting is worth; a missing or invalid setting reads as 1. */
export function hoursPerMeetingOf(category: UnitSource): number {
  const hpm = Number(category?.hoursPerMeeting);
  return hpm > 0 ? hpm : 1;
}

/** True for an hours-based category, the default for an unknown one. */
export function isHoursCategory(category: UnitSource): boolean {
  return category?.quotaUnit !== 'pertemuan';
}

/**
 * The quota a course grants, in its category's unit: hours for an
 * hours-based category, meetings otherwise. 0 for a course with no number.
 */
export function quotaForMeetings(meetings: number, category: UnitSource): number {
  const n = Number(meetings) || 0;
  if (n <= 0) return 0;
  return isHoursCategory(category) ? n * hoursPerMeetingOf(category) : n;
}

/** "10 Pertemuan (10 Jam)" or "10 Pertemuan"; '' when there is no number. */
export function courseDurationText(meetings: number, category: UnitSource): string {
  const n = Number(meetings) || 0;
  if (n <= 0) return '';
  if (!isHoursCategory(category)) return `${n} Pertemuan`;
  return `${n} Pertemuan (${formatHours(quotaForMeetings(n, category), 'id')} Jam)`;
}

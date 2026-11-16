import { courseDurationText, quotaForMeetings } from './course-duration';

// Mirrors TestRenderCourseDuration in core/handlers/coursecategories_test.go:
// the table and the landing page must say the same thing.
describe('courseDurationText', () => {
  const driving = (hoursPerMeeting: number) => ({ quotaUnit: 'jam' as const, hoursPerMeeting });
  const sewing = { quotaUnit: 'pertemuan' as const, hoursPerMeeting: 1.5 };

  it('states the hours an hours-based course buys', () => {
    expect(courseDurationText(10, driving(1))).toBe('10 Pertemuan (10 Jam)');
    expect(courseDurationText(10, driving(1.5))).toBe('10 Pertemuan (15 Jam)');
    expect(courseDurationText(5, driving(2.5))).toBe('5 Pertemuan (12,5 Jam)');
  });

  it('ignores the setting for a meetings category', () => {
    expect(courseDurationText(10, sewing)).toBe('10 Pertemuan');
  });

  it('reads a missing setting as one hour, never zero', () => {
    expect(courseDurationText(8, { quotaUnit: 'jam', hoursPerMeeting: 0 })).toBe('8 Pertemuan (8 Jam)');
    expect(courseDurationText(8, undefined)).toBe('8 Pertemuan (8 Jam)');
  });

  it('is empty for a course with no number', () => {
    expect(courseDurationText(0, driving(1))).toBe('');
  });
});

describe('quotaForMeetings', () => {
  it('converts meetings to hours only for an hours-based category', () => {
    expect(quotaForMeetings(10, { quotaUnit: 'jam', hoursPerMeeting: 1.5 })).toBe(15);
    expect(quotaForMeetings(10, { quotaUnit: 'pertemuan', hoursPerMeeting: 1.5 })).toBe(10);
    expect(quotaForMeetings(0, { quotaUnit: 'jam', hoursPerMeeting: 1 })).toBe(0);
  });
});

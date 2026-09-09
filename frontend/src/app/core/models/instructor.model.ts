export interface ScheduleSlot {
  day: string;
  timeSlot: string;
  /** 'Tersedia', 'Libur', or a student's name. The public read masks the
   *  third case to 'Terisi' — a booked slot must never publish who is in it. */
  status: string;
}

/**
 * An instructor. This IS a user with role='instructor' — the same row that
 * opens sessions, deducts quota and receives the daily schedule notification.
 *
 * There used to be a second, mock-only instructor list with its own names,
 * edited on this screen against routes that did not exist. Merging onto the
 * real user was deliberate: an instructor who cannot open a session is not an
 * instructor.
 */
export interface Instructor {
  id: number;
  /** users.full_name. Called `name` because the whole frontend already does. */
  name: string;
  /** Staff-only; withheld from the public roster. */
  username?: string;
  whatsapp?: string;
  gender: string;
  age: number;
  vehicle: string;
  transmission: string;
  /** Whether this instructor appears on the landing page. */
  isPublic?: boolean;
  /** Courses they teach. Empty means unrestricted rather than "teaches
   *  nothing", so enabling the mapping did not empty every picker. */
  courseIds?: number[];
  schedule: ScheduleSlot[];
}

/** Create/update body. Password is write-only; blank on update means unchanged. */
export interface InstructorInput {
  name: string;
  username?: string;
  password?: string;
  whatsapp?: string;
  gender: string;
  age: number;
  vehicle: string;
  transmission: string;
  isPublic?: boolean;
  courseIds?: number[];
}

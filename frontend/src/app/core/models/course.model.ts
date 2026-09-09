export interface Course {
  id: number;
  /** The category NAME, which is how it joins to CourseCategory. */
  category: string;
  programType: string;
  specifics: string;
  /**
   * The rendered display string ("24 Jam", "10 Pertemuan"). Written by the
   * gateway from `durationValue`, which is its only writer — so this is
   * read-only as far as the forms are concerned.
   */
  duration: string;
  /**
   * The numeric truth, in whatever unit the course's category declares. 0
   * means a legacy row whose free-text duration nobody has re-entered.
   */
  durationValue: number;
  price: number;
  registrationFee: number;
  remarks: string;
  /**
   * Generated upload name, not the uploader's filename. Blank means no upload,
   * and the catalogue falls back to the category image and then to a bundled
   * asset — so a catalogue with no uploads still renders.
   */
  imageName: string;
}

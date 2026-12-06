-- A CRM card's and a session's course_name holds a course's label,
-- "Category — Specifics". courses.category is varchar(64) and specifics
-- varchar(255), so a label runs to 64 + 3 + 255 = 322 characters. At
-- varchar(128) a course with a long description could be saved but never
-- attached to anything: the CRM screen refused it, and the website sign-up
-- for it failed on the insert. handlers.maxCourseNameRunes is this width.
-- Widening a varchar is a catalogue change in Postgres: no table rewrite.
ALTER TABLE students_crm ALTER COLUMN course_name TYPE varchar(330);
ALTER TABLE sessions ALTER COLUMN course_name TYPE varchar(330);

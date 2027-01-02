CREATE TABLE "semesters" (
  "id" uuid PRIMARY KEY DEFAULT (gen_random_uuid()),
  "academic_year" text NOT NULL,
  "term" smallint NOT NULL,
  "start_date" date NOT NULL,
  "end_date" date NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT (now()),
  "updated_at" timestamptz NOT NULL DEFAULT (now()),
  "deleted_at" timestamptz,
  CONSTRAINT "semesters_term_check" CHECK ("term" IN (1, 2)),
  CONSTRAINT "semesters_date_range_check" CHECK ("start_date" < "end_date")
);
CREATE UNIQUE INDEX "semesters_year_term_active_key" ON "semesters" ("academic_year", "term") WHERE "deleted_at" IS NULL;

-- Existing schedules are assigned to the even semester of 2026/2027.
INSERT INTO "semesters" ("academic_year", "term", "start_date", "end_date")
VALUES ('2026/2027', 2, '2027-01-01', '2027-06-30');

ALTER TABLE "schedules" ADD COLUMN "semester_id" uuid REFERENCES "semesters" ("id") DEFERRABLE INITIALLY IMMEDIATE;
UPDATE "schedules" SET "semester_id" = (SELECT "id" FROM "semesters" WHERE "academic_year" = '2026/2027' AND "term" = 2);
ALTER TABLE "schedules" ALTER COLUMN "semester_id" SET NOT NULL;
CREATE INDEX ON "schedules" ("semester_id", "class_id", "day_of_week");

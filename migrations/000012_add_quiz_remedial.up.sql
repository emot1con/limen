ALTER TABLE "quizzes" ADD COLUMN "remedial_quiz_id" uuid REFERENCES "quizzes"("id");
CREATE INDEX "idx_quizzes_remedial_quiz_id" ON "quizzes" ("remedial_quiz_id");
ALTER TABLE "quizzes" DROP CONSTRAINT "quizzes_exam_type_check";
ALTER TABLE "quizzes" ADD CONSTRAINT "quizzes_exam_type_check" CHECK ("exam_type" IN ('latihan', 'ulangan_harian', 'pts', 'pas', 'remedial'));

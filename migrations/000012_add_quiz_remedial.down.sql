ALTER TABLE "quizzes" DROP CONSTRAINT IF EXISTS "quizzes_exam_type_check";
ALTER TABLE "quizzes" ADD CONSTRAINT "quizzes_exam_type_check" CHECK ("exam_type" IN ('latihan', 'ulangan_harian', 'pts', 'pas'));
DROP INDEX IF EXISTS "idx_quizzes_remedial_quiz_id";
ALTER TABLE "quizzes" DROP COLUMN IF EXISTS "remedial_quiz_id";

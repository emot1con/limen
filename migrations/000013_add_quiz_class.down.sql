DROP INDEX IF EXISTS "idx_quizzes_class_id";
ALTER TABLE "quizzes" DROP COLUMN IF EXISTS "class_id";

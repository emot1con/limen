ALTER TABLE "quizzes" DROP CONSTRAINT IF EXISTS "quizzes_max_score_check";
ALTER TABLE "quizzes" DROP COLUMN IF EXISTS "max_score";

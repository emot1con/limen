ALTER TABLE "quizzes" ADD COLUMN "kkm" numeric;
ALTER TABLE "quizzes" ADD CONSTRAINT "quizzes_kkm_check" CHECK ("kkm" IS NULL OR ("kkm" >= 0 AND "kkm" <= 100));
ALTER TABLE "quiz_attempts" ADD COLUMN "lulus" boolean NOT NULL DEFAULT false;

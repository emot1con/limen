ALTER TABLE "quizzes" ADD COLUMN "max_score" numeric;
UPDATE "quizzes" SET "max_score" = 100 WHERE "exam_type" = 'remedial';
ALTER TABLE "quizzes" ADD CONSTRAINT "quizzes_max_score_check" CHECK ("max_score" IS NULL OR ("exam_type" = 'remedial' AND "max_score" > 0 AND "max_score" <= 100));

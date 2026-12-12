ALTER TABLE "questions" ADD COLUMN "points" numeric NOT NULL DEFAULT 1;
ALTER TABLE "questions" ALTER COLUMN "points" DROP DEFAULT;

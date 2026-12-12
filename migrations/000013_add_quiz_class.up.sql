ALTER TABLE "quizzes" ADD COLUMN "class_id" uuid REFERENCES "classes"("id");
CREATE INDEX "idx_quizzes_class_id" ON "quizzes" ("class_id");

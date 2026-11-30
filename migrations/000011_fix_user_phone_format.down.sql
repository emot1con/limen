ALTER TABLE "users" DROP CONSTRAINT IF EXISTS "users_phone_format_check";
ALTER TABLE "users" ADD CONSTRAINT "users_phone_format_check" CHECK ("phone" = '' OR "phone" ~ '^\\+62[0-9]{8,13}$');

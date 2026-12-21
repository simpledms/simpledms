-- reverse: add column "sso_check_due_at" to table: "sessions"
ALTER TABLE `sessions` DROP COLUMN `sso_check_due_at`;

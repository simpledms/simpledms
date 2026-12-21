-- add column "sso_check_due_at" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `sso_check_due_at` datetime NULL;

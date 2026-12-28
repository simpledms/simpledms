-- add column "tenant_id" to table: "mails"
ALTER TABLE `mails` ADD COLUMN `tenant_id` integer NULL;
-- add column "purge_started_at" to table: "tenants"
ALTER TABLE `tenants` ADD COLUMN `purge_started_at` datetime NULL;
-- add column "registration_session_hash" to table: "web_authn_challenges"
ALTER TABLE `web_authn_challenges` ADD COLUMN `registration_session_hash` text NULL;

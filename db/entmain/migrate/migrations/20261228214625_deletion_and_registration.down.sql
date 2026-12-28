-- reverse: add column "registration_session_hash" to table: "web_authn_challenges"
ALTER TABLE `web_authn_challenges` DROP COLUMN `registration_session_hash`;
-- reverse: add column "purge_started_at" to table: "tenants"
ALTER TABLE `tenants` DROP COLUMN `purge_started_at`;
-- reverse: add column "tenant_id" to table: "mails"
ALTER TABLE `mails` DROP COLUMN `tenant_id`;

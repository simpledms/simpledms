-- add column "is_sso_session" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `is_sso_session` bool NULL;
-- create "sso_connections" table
CREATE TABLE `sso_connections` (`id` integer NOT NULL PRIMARY KEY AUTOINCREMENT, `created_at` datetime NOT NULL, `updated_at` datetime NOT NULL, `issuer` text NOT NULL, `client_id` text NOT NULL, `client_secret` blob NOT NULL, `verified_at` datetime NULL, `is_required` bool NOT NULL DEFAULT (false), `created_by` integer NULL, `updated_by` integer NULL, `tenant_id` integer NOT NULL, CONSTRAINT `sso_connections_accounts_creator` FOREIGN KEY (`created_by`) REFERENCES `accounts` (`id`) ON DELETE NO ACTION, CONSTRAINT `sso_connections_accounts_updater` FOREIGN KEY (`updated_by`) REFERENCES `accounts` (`id`) ON DELETE NO ACTION, CONSTRAINT `sso_connections_tenants_sso_connection` FOREIGN KEY (`tenant_id`) REFERENCES `tenants` (`id`) ON DELETE NO ACTION);
-- create index "sso_connections_tenant_id_key" to table: "sso_connections"
CREATE UNIQUE INDEX `sso_connections_tenant_id_key` ON `sso_connections` (`tenant_id`);
-- create "sso_identities" table
CREATE TABLE `sso_identities` (`id` integer NOT NULL PRIMARY KEY AUTOINCREMENT, `created_at` datetime NOT NULL, `updated_at` datetime NOT NULL, `subject` text NOT NULL, `last_used_at` datetime NULL, `sso_connection_id` integer NOT NULL, `created_by` integer NULL, `updated_by` integer NULL, `account_id` integer NOT NULL, CONSTRAINT `sso_identities_sso_connections_identities` FOREIGN KEY (`sso_connection_id`) REFERENCES `sso_connections` (`id`) ON DELETE NO ACTION, CONSTRAINT `sso_identities_accounts_creator` FOREIGN KEY (`created_by`) REFERENCES `accounts` (`id`) ON DELETE NO ACTION, CONSTRAINT `sso_identities_accounts_updater` FOREIGN KEY (`updated_by`) REFERENCES `accounts` (`id`) ON DELETE NO ACTION, CONSTRAINT `sso_identities_accounts_account` FOREIGN KEY (`account_id`) REFERENCES `accounts` (`id`) ON DELETE CASCADE);
-- create index "ssoidentity_sso_connection_id_subject" to table: "sso_identities"
CREATE UNIQUE INDEX `ssoidentity_sso_connection_id_subject` ON `sso_identities` (`sso_connection_id`, `subject`);
-- create index "ssoidentity_sso_connection_id_account_id" to table: "sso_identities"
CREATE UNIQUE INDEX `ssoidentity_sso_connection_id_account_id` ON `sso_identities` (`sso_connection_id`, `account_id`);
-- create index "ssoidentity_account_id" to table: "sso_identities"
CREATE INDEX `ssoidentity_account_id` ON `sso_identities` (`account_id`);

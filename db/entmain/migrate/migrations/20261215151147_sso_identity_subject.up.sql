-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_sso_identities" table
CREATE TABLE `new_sso_identities` (`id` integer NOT NULL PRIMARY KEY AUTOINCREMENT, `created_at` datetime NOT NULL, `updated_at` datetime NOT NULL, `subject` text NULL, `last_used_at` datetime NULL, `sso_connection_id` integer NOT NULL, `created_by` integer NULL, `updated_by` integer NULL, `account_id` integer NOT NULL, CONSTRAINT `sso_identities_sso_connections_identities` FOREIGN KEY (`sso_connection_id`) REFERENCES `sso_connections` (`id`) ON DELETE NO ACTION, CONSTRAINT `sso_identities_accounts_creator` FOREIGN KEY (`created_by`) REFERENCES `accounts` (`id`) ON DELETE NO ACTION, CONSTRAINT `sso_identities_accounts_updater` FOREIGN KEY (`updated_by`) REFERENCES `accounts` (`id`) ON DELETE NO ACTION, CONSTRAINT `sso_identities_accounts_account` FOREIGN KEY (`account_id`) REFERENCES `accounts` (`id`) ON DELETE CASCADE);
-- copy rows from old table "sso_identities" to new temporary table "new_sso_identities"
INSERT INTO `new_sso_identities` (`id`, `created_at`, `updated_at`, `subject`, `last_used_at`, `sso_connection_id`, `created_by`, `updated_by`, `account_id`) SELECT `id`, `created_at`, `updated_at`, `subject`, `last_used_at`, `sso_connection_id`, `created_by`, `updated_by`, `account_id` FROM `sso_identities`;
-- drop "sso_identities" table after copying rows
DROP TABLE `sso_identities`;
-- rename temporary table "new_sso_identities" to "sso_identities"
ALTER TABLE `new_sso_identities` RENAME TO `sso_identities`;
-- create index "ssoidentity_sso_connection_id_subject" to table: "sso_identities"
CREATE UNIQUE INDEX `ssoidentity_sso_connection_id_subject` ON `sso_identities` (`sso_connection_id`, `subject`);
-- create index "ssoidentity_sso_connection_id_account_id" to table: "sso_identities"
CREATE UNIQUE INDEX `ssoidentity_sso_connection_id_account_id` ON `sso_identities` (`sso_connection_id`, `account_id`);
-- create index "ssoidentity_account_id" to table: "sso_identities"
CREATE INDEX `ssoidentity_account_id` ON `sso_identities` (`account_id`);
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;

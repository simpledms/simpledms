-- reverse: create index "ssoidentity_account_id" to table: "sso_identities"
DROP INDEX `ssoidentity_account_id`;
-- reverse: create index "ssoidentity_sso_connection_id_account_id" to table: "sso_identities"
DROP INDEX `ssoidentity_sso_connection_id_account_id`;
-- reverse: create index "ssoidentity_sso_connection_id_subject" to table: "sso_identities"
DROP INDEX `ssoidentity_sso_connection_id_subject`;
-- reverse: create "sso_identities" table
DROP TABLE `sso_identities`;
-- reverse: create index "sso_connections_tenant_id_key" to table: "sso_connections"
DROP INDEX `sso_connections_tenant_id_key`;
-- reverse: create "sso_connections" table
DROP TABLE `sso_connections`;
-- reverse: add column "is_sso_session" to table: "sessions"
ALTER TABLE `sessions` DROP COLUMN `is_sso_session`;

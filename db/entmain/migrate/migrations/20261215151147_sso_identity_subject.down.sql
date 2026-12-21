-- reverse: create index "ssoidentity_account_id" to table: "sso_identities"
DROP INDEX `ssoidentity_account_id`;
-- reverse: create index "ssoidentity_sso_connection_id_account_id" to table: "sso_identities"
DROP INDEX `ssoidentity_sso_connection_id_account_id`;
-- reverse: create index "ssoidentity_sso_connection_id_subject" to table: "sso_identities"
DROP INDEX `ssoidentity_sso_connection_id_subject`;
-- reverse: create "new_sso_identities" table
DROP TABLE `new_sso_identities`;

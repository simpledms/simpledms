-- reverse: create index "webdavcredential_account_id_tenant_id_space_public_id_label" to table: "web_dav_credentials"
DROP INDEX `webdavcredential_account_id_tenant_id_space_public_id_label`;
-- reverse: drop index "webdavcredential_tenant_id_space_public_id_label" from table: "web_dav_credentials"
CREATE UNIQUE INDEX `webdavcredential_tenant_id_space_public_id_label` ON `web_dav_credentials` (`tenant_id`, `space_public_id`, `label`);

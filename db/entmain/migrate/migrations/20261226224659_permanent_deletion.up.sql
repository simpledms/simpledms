-- add column "permanent_deletion_disabled_at" to table: "tenants"
ALTER TABLE `tenants` ADD COLUMN `permanent_deletion_disabled_at` datetime NULL;
-- add column "last_used_at" to table: "mcp_credentials"
ALTER TABLE `mcp_credentials` ADD COLUMN `last_used_at` datetime NULL;

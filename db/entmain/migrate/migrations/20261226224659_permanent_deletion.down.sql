-- reverse: add column "last_used_at" to table: "mcp_credentials"
ALTER TABLE `mcp_credentials` DROP COLUMN `last_used_at`;
-- reverse: add column "permanent_deletion_disabled_at" to table: "tenants"
ALTER TABLE `tenants` DROP COLUMN `permanent_deletion_disabled_at`;

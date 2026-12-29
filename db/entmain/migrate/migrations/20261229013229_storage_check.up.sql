-- add column "storage_checked_at" to table: "tenants"
ALTER TABLE `tenants` ADD COLUMN `storage_checked_at` datetime NULL;

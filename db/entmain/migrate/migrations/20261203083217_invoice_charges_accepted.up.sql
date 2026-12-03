-- add column "invoice_charges_accepted_at" to table: "tenants"
ALTER TABLE `tenants` ADD COLUMN `invoice_charges_accepted_at` datetime NULL;

-- add column "can_upload_to_inbox" to table: "web_dav_credentials"
ALTER TABLE `web_dav_credentials` ADD COLUMN `can_upload_to_inbox` bool NOT NULL DEFAULT true;
-- add column "can_read_inbox" to table: "web_dav_credentials"
ALTER TABLE `web_dav_credentials` ADD COLUMN `can_read_inbox` bool NOT NULL DEFAULT false;
-- add column "can_read_files" to table: "web_dav_credentials"
ALTER TABLE `web_dav_credentials` ADD COLUMN `can_read_files` bool NOT NULL DEFAULT false;

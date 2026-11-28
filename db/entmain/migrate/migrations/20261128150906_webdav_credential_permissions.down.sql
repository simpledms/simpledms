-- reverse: add column "can_read_files" to table: "web_dav_credentials"
ALTER TABLE `web_dav_credentials` DROP COLUMN `can_read_files`;
-- reverse: add column "can_read_inbox" to table: "web_dav_credentials"
ALTER TABLE `web_dav_credentials` DROP COLUMN `can_read_inbox`;
-- reverse: add column "can_upload_to_inbox" to table: "web_dav_credentials"
ALTER TABLE `web_dav_credentials` DROP COLUMN `can_upload_to_inbox`;

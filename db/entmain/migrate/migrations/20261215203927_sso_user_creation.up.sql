-- add column "user_creation_domains" to table: "sso_connections"
ALTER TABLE `sso_connections` ADD COLUMN `user_creation_domains` json NOT NULL DEFAULT '[]';

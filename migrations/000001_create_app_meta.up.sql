-- Roll back deliberately with the companion .down.sql using the upstream tool.
-- app_meta holds derived application metadata.
CREATE TABLE app_meta (
    `key` VARCHAR(191) COLLATE utf8mb4_bin NOT NULL,
    `value` VARCHAR(1024) COLLATE utf8mb4_bin NOT NULL,
    PRIMARY KEY (`key`)
) ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin;

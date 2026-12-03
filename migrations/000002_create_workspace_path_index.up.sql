CREATE TABLE workspace_path_index (
    workspace_id CHAR(26) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    path_key_hash BINARY(32) NOT NULL,
    rel_path VARCHAR(1024) COLLATE utf8mb4_bin NOT NULL,
    PRIMARY KEY (workspace_id, path_key_hash)
) ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin;

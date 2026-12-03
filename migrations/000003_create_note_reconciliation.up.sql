CREATE TABLE IF NOT EXISTS notes (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
    workspace_id CHAR(26) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    path_key_hash BINARY(32) NOT NULL,
    rel_path VARCHAR(1024) COLLATE utf8mb4_bin NOT NULL,
    filename VARCHAR(255) COLLATE utf8mb4_bin NOT NULL,
    title VARCHAR(512) NOT NULL,
    body_text LONGTEXT NOT NULL,
    content_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    size_bytes BIGINT UNSIGNED NOT NULL,
    indexed_at DATETIME(6) NOT NULL,
    UNIQUE KEY uq_notes_path (workspace_id, path_key_hash),
    KEY idx_notes_rec (workspace_id, indexed_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS applied_operations (
    operation_id CHAR(26) CHARACTER SET ascii COLLATE ascii_bin NOT NULL PRIMARY KEY,
    workspace_id CHAR(26) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    applied_at DATETIME(6) NOT NULL,
    KEY idx_applied_workspace (workspace_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

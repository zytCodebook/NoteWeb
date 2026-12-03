-- Rollback drops derived search metadata. Rebuild from canonical Markdown after upgrading again.
ALTER TABLE notes
    ADD COLUMN frontmatter_note_id VARCHAR(26) COLLATE utf8mb4_bin NULL,
    ADD COLUMN mtime_ns BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN front_matter JSON NULL,
    ADD UNIQUE KEY uq_notes_scope_id (workspace_id, id),
    ADD KEY idx_notes_fmid (workspace_id, frontmatter_note_id),
    ADD FULLTEXT KEY ft_notes_text (title, body_text) WITH PARSER ngram;

CREATE TABLE tags (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
    workspace_id CHAR(26) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    name VARCHAR(128) COLLATE utf8mb4_bin NOT NULL,
    UNIQUE KEY uq_tags_name (workspace_id, name),
    UNIQUE KEY uq_tags_scope_id (workspace_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE note_tags (
    workspace_id CHAR(26) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    note_pk BIGINT UNSIGNED NOT NULL,
    tag_pk BIGINT UNSIGNED NOT NULL,
    PRIMARY KEY (workspace_id, note_pk, tag_pk),
    FOREIGN KEY (workspace_id, note_pk) REFERENCES notes(workspace_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (workspace_id, tag_pk) REFERENCES tags(workspace_id, id) ON DELETE RESTRICT
) ENGINE=InnoDB;

CREATE TABLE links (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
    workspace_id CHAR(26) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    source_note_pk BIGINT UNSIGNED NOT NULL,
    target_note_pk BIGINT UNSIGNED NULL,
    target_path_key BINARY(32) NOT NULL,
    target_text VARCHAR(512) COLLATE utf8mb4_bin NOT NULL,
    UNIQUE KEY uq_links_source_target (workspace_id, source_note_pk, target_text),
    FOREIGN KEY (workspace_id, source_note_pk) REFERENCES notes(workspace_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (workspace_id, target_note_pk) REFERENCES notes(workspace_id, id) ON DELETE RESTRICT
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

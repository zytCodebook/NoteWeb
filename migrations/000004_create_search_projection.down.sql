-- Derived data only. After restoring this migration, rebuild from canonical Markdown.
DELETE FROM app_meta WHERE LEFT(`key`, 19) = 'projection_version:';
DROP TABLE IF EXISTS links;
DROP TABLE IF EXISTS note_tags;
DROP TABLE IF EXISTS tags;
ALTER TABLE notes DROP INDEX ft_notes_text, DROP INDEX idx_notes_fmid, DROP INDEX uq_notes_scope_id,
    DROP COLUMN front_matter, DROP COLUMN mtime_ns, DROP COLUMN frontmatter_note_id;

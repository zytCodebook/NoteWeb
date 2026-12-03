package indexstore

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"

	"devknowledge/internal/fsroot"
	"devknowledge/internal/notemeta"
	"devknowledge/internal/pathkey"
	"devknowledge/internal/service"

	driver "github.com/go-sql-driver/mysql"
)

var errOperationApplied = errors.New("index operation already applied")

func (s *Store) withAppliedOperation(ctx context.Context, op, workspace string, meta service.IndexMetadata, apply func(*sql.Tx) error) error {
	err := s.withCurrentPathIndex(ctx, workspace, meta, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO applied_operations(operation_id, workspace_id, applied_at) VALUES(?,?,UTC_TIMESTAMP(6))", op, workspace)
		var duplicate *driver.MySQLError
		if errors.As(err, &duplicate) && duplicate.Number == 1062 {
			return errOperationApplied
		}
		if err != nil {
			return err
		}
		return apply(tx)
	})
	if errors.Is(err, errOperationApplied) {
		return nil
	}
	return err
}

func indexedNote(row service.IndexedPath, data []byte) service.IndexedNote {
	return service.IndexedNote{IndexedPath: row, ContentHash: fsroot.Revision(data), Size: int64(len(data)), Note: notemeta.Parse(row.RelativePath, data)}
}

func (s *Store) ApplyNote(ctx context.Context, op, workspace string, metadata service.IndexMetadata, codec pathkey.Codec, row service.IndexedPath, data []byte) error {
	return s.withAppliedOperation(ctx, op, workspace, metadata, func(tx *sql.Tx) error {
		if err := writeNote(ctx, tx, workspace, codec, indexedNote(row, data)); err != nil {
			return err
		}
		return resolveLinks(ctx, tx, workspace)
	})
}

// ApplyMutation publishes the derived change and its retry marker together.
func (s *Store) ApplyMutation(ctx context.Context, op, workspace string, meta service.IndexMetadata, codec pathkey.Codec, old, next *service.IndexedPath, data []byte) error {
	return s.withAppliedOperation(ctx, op, workspace, meta, func(tx *sql.Tx) error {
		if old != nil {
			previous, err := lookup(ctx, tx, workspace, old.Hash)
			if err == nil {
				if err := old.CheckExisting(codec, previous); err != nil {
					return err
				}
			} else if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			var pk uint64
			err = tx.QueryRowContext(ctx, "SELECT id FROM notes WHERE workspace_id=? AND path_key_hash=? FOR UPDATE", workspace, old.Hash[:]).Scan(&pk)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			switch {
			case next == nil && pk != 0:
				if err := removeIndexedNote(ctx, tx, workspace, pk); err != nil {
					return err
				}
			case next != nil && old.Hash != next.Hash && pk != 0:
				if err := put(ctx, tx, workspace, codec, *next); err != nil {
					return err
				}
				var stale uint64
				err := tx.QueryRowContext(ctx, "SELECT id FROM notes WHERE workspace_id=? AND path_key_hash=? FOR UPDATE", workspace, next.Hash[:]).Scan(&stale)
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				if stale != 0 {
					if err := removeIndexedNote(ctx, tx, workspace, stale); err != nil {
						return err
					}
				}
				if _, err := tx.ExecContext(ctx, "UPDATE notes SET path_key_hash=? WHERE workspace_id=? AND id=?", next.Hash[:], workspace, pk); err != nil {
					return err
				}
			}
			if next == nil || old.Hash != next.Hash {
				if _, err := tx.ExecContext(ctx, "DELETE FROM workspace_path_index WHERE workspace_id=? AND path_key_hash=?", workspace, old.Hash[:]); err != nil {
					return err
				}
			}
		}
		if next != nil {
			if err := writeNote(ctx, tx, workspace, codec, indexedNote(*next, data)); err != nil {
				return err
			}
		}
		if err := resolveLinks(ctx, tx, workspace); err != nil {
			return err
		}
		return cleanTags(ctx, tx, workspace)
	})
}

func removeIndexedNote(ctx context.Context, tx *sql.Tx, workspace string, pk uint64) error {
	for _, query := range []string{
		"DELETE FROM note_tags WHERE workspace_id=? AND note_pk=?",
		"DELETE FROM links WHERE workspace_id=? AND source_note_pk=?",
		"UPDATE links SET target_note_pk=NULL WHERE workspace_id=? AND target_note_pk=?",
		"DELETE FROM notes WHERE workspace_id=? AND id=?",
	} {
		if _, err := tx.ExecContext(ctx, query, workspace, pk); err != nil {
			return err
		}
	}
	return nil
}

package indexstore

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"math"
	"strconv"

	"devknowledge/internal/pathkey"
	"devknowledge/internal/service"

	driver "github.com/go-sql-driver/mysql"
)

func pathMetaKeys(id string) [3]string {
	return [3]string{"path_key_profile:" + id, "path_key_fold_version:" + id, "index_generation:" + id}
}

type metaReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readPathMeta(ctx context.Context, db metaReader, id string, lock bool) (service.IndexMetadata, error) {
	keys := pathMetaKeys(id)
	query := "SELECT `key`, `value` FROM app_meta WHERE `key` IN (?,?,?)"
	if lock {
		query += " FOR UPDATE"
	}
	rows, err := db.QueryContext(ctx, query, keys[0], keys[1], keys[2])
	if err != nil {
		return service.IndexMetadata{}, err
	}
	defer rows.Close()
	values := make(map[string]string, 3)
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return service.IndexMetadata{}, err
		}
		values[key] = value
	}
	generation, err := strconv.ParseUint(values[keys[2]], 10, 64)
	if err != nil {
		generation = 0
	}
	return service.IndexMetadata{Version: pathkey.Version{Profile: values[keys[0]], Fold: values[keys[1]]}, Generation: generation}, rows.Err()
}

func (s *Store) Metadata(ctx context.Context, id string) (service.IndexMetadata, error) {
	return readPathMeta(ctx, s.sql, id, false)
}

func lookup(ctx context.Context, tx *sql.Tx, id string, hash [32]byte) (string, error) {
	var path string
	err := tx.QueryRowContext(ctx, "SELECT rel_path FROM workspace_path_index WHERE workspace_id=? AND path_key_hash=? FOR UPDATE", id, hash[:]).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fs.ErrNotExist
	}
	return path, err
}

func put(ctx context.Context, tx *sql.Tx, id string, codec pathkey.Codec, row service.IndexedPath) error {
	existing, err := lookup(ctx, tx, id, row.Hash)
	if errors.Is(err, fs.ErrNotExist) {
		_, err = tx.ExecContext(ctx, "INSERT INTO workspace_path_index(workspace_id,path_key_hash,rel_path) VALUES(?,?,?)", id, row.Hash[:], row.RelativePath)
		var duplicate *driver.MySQLError
		if !errors.As(err, &duplicate) || duplicate.Number != 1062 {
			return err
		}
		existing, err = lookup(ctx, tx, id, row.Hash)
	}
	if err != nil {
		return err
	}
	if err := row.CheckExisting(codec, existing); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE workspace_path_index SET rel_path=? WHERE workspace_id=? AND path_key_hash=?", row.RelativePath, id, row.Hash[:])
	return err
}

func (s *Store) withCurrentPathIndex(ctx context.Context, id string, want service.IndexMetadata, fn func(*sql.Tx) error) error {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	actual, err := readPathMeta(ctx, tx, id, true)
	if err != nil {
		return err
	}
	if actual != want || want.Generation == 0 || want.Profile == "" || want.Fold == "" {
		return service.ErrPathKey
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) LookupPath(ctx context.Context, id string, expected service.IndexMetadata, hash [32]byte) (string, error) {
	var path string
	err := s.withCurrentPathIndex(ctx, id, expected, func(tx *sql.Tx) error {
		var err error
		path, err = lookup(ctx, tx, id, hash)
		return err
	})
	return path, err
}

func (s *Store) PutPath(ctx context.Context, id string, expected service.IndexMetadata, codec pathkey.Codec, row service.IndexedPath) error {
	return s.withCurrentPathIndex(ctx, id, expected, func(tx *sql.Tx) error {
		return put(ctx, tx, id, codec, row)
	})
}

func (s *Store) RebuildPaths(ctx context.Context, id string, local service.IndexMetadata, codec pathkey.Codec, rows []service.IndexedPath, verify func() error) (service.IndexMetadata, error) {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return service.IndexMetadata{}, err
	}
	defer tx.Rollback()
	db, err := readPathMeta(ctx, tx, id, true)
	if err != nil {
		return service.IndexMetadata{}, err
	}
	generation := max(local.Generation, db.Generation)
	if generation == math.MaxUint64 {
		return service.IndexMetadata{}, errors.New("path index generation exhausted")
	}
	next := service.IndexMetadata{Version: codec.Version(), Generation: generation + 1}
	if _, err := tx.ExecContext(ctx, "DELETE FROM workspace_path_index WHERE workspace_id=?", id); err != nil {
		return service.IndexMetadata{}, err
	}
	for _, row := range rows {
		if err := put(ctx, tx, id, codec, row); err != nil {
			return service.IndexMetadata{}, err
		}
	}
	if err := verify(); err != nil {
		return service.IndexMetadata{}, err
	}
	keys := pathMetaKeys(id)
	values := [3]string{next.Profile, next.Fold, strconv.FormatUint(next.Generation, 10)}
	for i, key := range keys {
		if _, err := tx.ExecContext(ctx, "INSERT INTO app_meta(`key`,`value`) VALUES(?,?) ON DUPLICATE KEY UPDATE `value`=?", key, values[i], values[i]); err != nil {
			return service.IndexMetadata{}, err
		}
	}
	return next, tx.Commit()
}

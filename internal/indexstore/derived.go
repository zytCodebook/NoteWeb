package indexstore

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"path"
	"strconv"

	"devknowledge/internal/pathkey"
	"devknowledge/internal/service"
)

func projectionKey(id string) string { return "projection_version:" + id }

func projectionReady(ctx context.Context, tx *sql.Tx, id string, generation uint64) (bool, error) {
	var value string
	err := tx.QueryRowContext(ctx, "SELECT `value` FROM app_meta WHERE `key`=?", projectionKey(id)).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return value == strconv.FormatUint(generation, 10), err
}

func (s *Store) ProjectionReady(ctx context.Context, id string, expected service.IndexMetadata) (bool, error) {
	tx, err := s.sql.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	current, err := readPathMeta(ctx, tx, id, false)
	if err != nil || current != expected || current.Generation == 0 {
		return false, err
	}
	return projectionReady(ctx, tx, id, current.Generation)
}

func writeNote(ctx context.Context, tx *sql.Tx, id string, codec pathkey.Codec, row service.IndexedNote) error {
	if err := put(ctx, tx, id, codec, row.IndexedPath); err != nil {
		return err
	}
	var front any
	if len(row.Note.FrontMatter) > 0 {
		front = string(row.Note.FrontMatter)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO notes (workspace_id,path_key_hash,rel_path,filename,title,body_text,content_hash,size_bytes,mtime_ns,frontmatter_note_id,front_matter,indexed_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,UTC_TIMESTAMP(6)) AS new_note
		ON DUPLICATE KEY UPDATE rel_path=new_note.rel_path,filename=new_note.filename,title=new_note.title,body_text=new_note.body_text,
		content_hash=new_note.content_hash,size_bytes=new_note.size_bytes,mtime_ns=new_note.mtime_ns,
		frontmatter_note_id=new_note.frontmatter_note_id,front_matter=new_note.front_matter,indexed_at=new_note.indexed_at`,
		id, row.Hash[:], row.RelativePath, path.Base(row.RelativePath), row.Note.Title, row.Note.Body, row.ContentHash, row.Size, row.Mtime, row.Note.ID, front)
	if err != nil {
		return err
	}
	var pk uint64
	if err := tx.QueryRowContext(ctx, "SELECT id FROM notes WHERE workspace_id=? AND path_key_hash=?", id, row.Hash[:]).Scan(&pk); err != nil {
		return err
	}
	for _, query := range []string{"DELETE FROM note_tags WHERE workspace_id=? AND note_pk=?", "DELETE FROM links WHERE workspace_id=? AND source_note_pk=?"} {
		if _, err := tx.ExecContext(ctx, query, id, pk); err != nil {
			return err
		}
	}
	for _, tag := range row.Note.Tags {
		if _, err := tx.ExecContext(ctx, "INSERT INTO tags(workspace_id,name) VALUES(?,?) ON DUPLICATE KEY UPDATE name=name", id, tag); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO note_tags(workspace_id,note_pk,tag_pk) SELECT workspace_id,?,id FROM tags WHERE workspace_id=? AND name=?", pk, id, tag); err != nil {
			return err
		}
	}
	for _, link := range row.Note.Links {
		_, hash, err := codec.Key(link.Path)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO links(workspace_id,source_note_pk,target_path_key,target_text) VALUES(?,?,?,?)", id, pk, hash[:], link.Text); err != nil {
			return err
		}
	}
	return nil
}

func resolveLinks(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `UPDATE links l LEFT JOIN notes n ON n.workspace_id=l.workspace_id AND n.path_key_hash=l.target_path_key
		SET l.target_note_pk=n.id WHERE l.workspace_id=? AND NOT (l.target_note_pk <=> n.id)`, id)
	return err
}

func cleanTags(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE t FROM tags t LEFT JOIN note_tags nt ON nt.workspace_id=t.workspace_id AND nt.tag_pk=t.id
		WHERE t.workspace_id=? AND nt.tag_pk IS NULL`, id)
	return err
}

func (s *Store) RebuildNotes(ctx context.Context, id string, local service.IndexMetadata, codec pathkey.Codec, rows []service.IndexedNote, verify func() error) (service.IndexMetadata, error) {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return service.IndexMetadata{}, err
	}
	defer tx.Rollback()
	db, err := readPathMeta(ctx, tx, id, true)
	if err != nil {
		return service.IndexMetadata{}, err
	}
	latest := max(local.Generation, db.Generation)
	if latest == math.MaxUint64 {
		return service.IndexMetadata{}, errors.New("index generation exhausted")
	}
	for _, table := range []string{"note_tags", "links", "tags", "notes", "applied_operations", "workspace_path_index"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE workspace_id=?", id); err != nil {
			return service.IndexMetadata{}, err
		}
	}
	if err := insertRebuiltNotes(ctx, tx, id, codec, rows); err != nil {
		return service.IndexMetadata{}, err
	}
	if err := resolveLinks(ctx, tx, id); err != nil {
		return service.IndexMetadata{}, err
	}
	if err := verifyNotes(ctx, tx, id, codec, rows); err != nil {
		return service.IndexMetadata{}, err
	}
	if err := verify(); err != nil {
		return service.IndexMetadata{}, err
	}
	next := service.IndexMetadata{Version: codec.Version(), Generation: latest + 1}
	keys := pathMetaKeys(id)
	generation := strconv.FormatUint(next.Generation, 10)
	values := [4]string{next.Profile, next.Fold, generation, generation}
	for i, key := range [4]string{keys[0], keys[1], keys[2], projectionKey(id)} {
		value := values[i]
		if _, err := tx.ExecContext(ctx, "INSERT INTO app_meta(`key`,`value`) VALUES(?,?) ON DUPLICATE KEY UPDATE `value`=?", key, value, value); err != nil {
			return service.IndexMetadata{}, err
		}
	}
	return next, tx.Commit()
}

type indexedState struct {
	ID                   uint64
	Path, Hash, Advisory string
	Mtime, Size          int64
}

func noteStates(ctx context.Context, tx *sql.Tx, id string) (map[[32]byte]indexedState, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,path_key_hash,rel_path,content_hash,mtime_ns,size_bytes,COALESCE(frontmatter_note_id,'') FROM notes WHERE workspace_id=?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := map[[32]byte]indexedState{}
	for rows.Next() {
		var state indexedState
		var data []byte
		if err := rows.Scan(&state.ID, &data, &state.Path, &state.Hash, &state.Mtime, &state.Size, &state.Advisory); err != nil {
			return nil, err
		}
		if len(data) != 32 {
			return nil, service.ErrPathKey
		}
		states[[32]byte(data)] = state
	}
	return states, rows.Err()
}

func verifyNotes(ctx context.Context, tx *sql.Tx, id string, codec pathkey.Codec, expected []service.IndexedNote) error {
	states, err := noteStates(ctx, tx, id)
	if err != nil {
		return err
	}
	var paths int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM workspace_path_index WHERE workspace_id=?", id).Scan(&paths); err != nil {
		return err
	}
	if len(states) != len(expected) || paths != len(expected) {
		return errors.New("indexed note counts differ from scan")
	}
	for _, row := range expected {
		state, ok := states[row.Hash]
		_, hash, err := codec.Key(state.Path)
		if !ok || err != nil || hash != row.Hash || state.Path != row.RelativePath || state.Hash != row.ContentHash || state.Mtime != row.Mtime || state.Size != row.Size {
			return errors.New("indexed note differs from scan")
		}
	}
	return nil
}

func (s *Store) ReconcileNotes(ctx context.Context, id string, meta service.IndexMetadata, codec pathkey.Codec, rows []service.IndexedNote, verify func() error) (int, error) {
	var renames int
	err := s.withCurrentPathIndex(ctx, id, meta, func(tx *sql.Tx) error {
		ready, err := projectionReady(ctx, tx, id, meta.Generation)
		if err != nil {
			return err
		}
		if !ready {
			return service.ErrPathKey
		}
		old, err := noteStates(ctx, tx, id)
		if err != nil {
			return err
		}
		incoming := make(map[[32]byte]service.IndexedNote, len(rows))
		for _, row := range rows {
			incoming[row.Hash] = row
		}
		unchanged := len(old) == len(rows)
		if unchanged {
			for _, row := range rows {
				if !sameIndexedNote(old[row.Hash], row) {
					unchanged = false
					break
				}
			}
		}
		if unchanged {
			var paths int
			if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM workspace_path_index WHERE workspace_id=?", id).Scan(&paths); err != nil {
				return err
			}
			if paths == len(rows) {
				// The verified scan already hashed every note. No derived mutation
				// needs a second disk verification in this unchanged transaction.
				return nil
			}
		}
		renames = associatedRenames(old, incoming)
		for hash, state := range old {
			if _, ok := incoming[hash]; ok {
				continue
			}
			for _, query := range []string{"DELETE FROM note_tags WHERE workspace_id=? AND note_pk=?", "DELETE FROM links WHERE workspace_id=? AND source_note_pk=?", "UPDATE links SET target_note_pk=NULL WHERE workspace_id=? AND target_note_pk=?", "DELETE FROM notes WHERE workspace_id=? AND id=?"} {
				if _, err := tx.ExecContext(ctx, query, id, state.ID); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM workspace_path_index WHERE workspace_id=? AND path_key_hash=?", id, hash[:]); err != nil {
				return err
			}
		}
		for _, row := range rows {
			state := old[row.Hash]
			if sameIndexedNote(state, row) {
				continue
			}
			if err := writeNote(ctx, tx, id, codec, row); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE p FROM workspace_path_index p LEFT JOIN notes n ON n.workspace_id=p.workspace_id AND n.path_key_hash=p.path_key_hash WHERE p.workspace_id=? AND n.id IS NULL`, id); err != nil {
			return err
		}
		if err := resolveLinks(ctx, tx, id); err != nil {
			return err
		}
		if err := cleanTags(ctx, tx, id); err != nil {
			return err
		}
		if err := verifyNotes(ctx, tx, id, codec, rows); err != nil {
			return err
		}
		return verify()
	})
	return renames, err
}

func sameIndexedNote(state indexedState, row service.IndexedNote) bool {
	return state.Path == row.RelativePath && state.Hash == row.ContentHash && state.Mtime == row.Mtime && state.Size == row.Size
}

func associatedRenames(old map[[32]byte]indexedState, incoming map[[32]byte]service.IndexedNote) int {
	type counts struct{ before, after int }
	keys := map[string]counts{}
	add := func(key string, before bool) {
		c := keys[key]
		if before {
			c.before++
		} else {
			c.after++
		}
		keys[key] = c
	}
	for _, row := range old {
		add("h"+row.Hash, true)
		if row.Advisory != "" {
			add("i"+row.Advisory, true)
		}
	}
	for _, row := range incoming {
		add("h"+row.ContentHash, false)
		if row.Note.ID != nil {
			add("i"+*row.Note.ID, false)
		}
	}
	byHash, byID := map[string][32]byte{}, map[string][32]byte{}
	for hash, row := range old {
		if _, ok := incoming[hash]; ok {
			continue
		}
		if keys["h"+row.Hash] == (counts{1, 1}) {
			byHash[row.Hash] = hash
		}
		if row.Advisory != "" && keys["i"+row.Advisory] == (counts{1, 1}) {
			byID[row.Advisory] = hash
		}
	}
	used := map[[32]byte]int{}
	for hash, row := range incoming {
		if _, ok := old[hash]; ok {
			continue
		}
		idHash, idOK := [32]byte{}, false
		if row.Note.ID != nil {
			idHash, idOK = byID[*row.Note.ID]
		}
		before, ok := byHash[row.ContentHash]
		if ok && row.Note.ID != nil && old[before].Advisory != "" && old[before].Advisory != *row.Note.ID {
			ok = false
		}
		if ok && idOK && before != idHash {
			continue
		}
		if !ok {
			before, ok = idHash, idOK
		}
		if ok {
			used[before]++
		}
	}
	result := 0
	for _, count := range used {
		if count == 1 {
			result++
		}
	}
	return result
}

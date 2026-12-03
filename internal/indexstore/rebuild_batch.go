package indexstore

import (
	"bytes"
	"context"
	"database/sql"
	"path"
	"strings"
	"time"

	"devknowledge/internal/pathkey"
	"devknowledge/internal/service"
)

func insertRebuiltNotes(ctx context.Context, tx *sql.Tx, workspace string, codec pathkey.Codec, notes []service.IndexedNote) error {
	var paths, rows, tags [][]any
	indexedAt := time.Now().UTC()
	seen := make(map[[32]byte]bool, len(notes))
	tagSeen := map[string]bool{}
	for i := range notes {
		row := &notes[i]
		key, hash, err := codec.Key(row.RelativePath)
		if err != nil || hash != row.Hash || !bytes.Equal(key, row.Bytes) {
			return service.ErrPathKey
		}
		if seen[hash] {
			return pathkey.ErrCollision
		}
		seen[hash] = true
		paths = append(paths, []any{workspace, row.Hash[:], row.RelativePath})
		var front any
		if len(row.Note.FrontMatter) > 0 {
			front = string(row.Note.FrontMatter)
		}
		rows = append(rows, []any{workspace, row.Hash[:], row.RelativePath, path.Base(row.RelativePath), row.Note.Title, row.Note.Body,
			row.ContentHash, row.Size, row.Mtime, row.Note.ID, front, indexedAt})
		for _, tag := range row.Note.Tags {
			if !tagSeen[tag] {
				tags = append(tags, []any{workspace, tag})
				tagSeen[tag] = true
			}
		}
	}
	if err := insertIndexRows(ctx, tx, "INSERT INTO workspace_path_index(workspace_id,path_key_hash,rel_path) VALUES ", paths); err != nil {
		return err
	}
	if err := insertIndexRows(ctx, tx, `INSERT INTO notes(workspace_id,path_key_hash,rel_path,filename,title,body_text,content_hash,size_bytes,mtime_ns,frontmatter_note_id,front_matter,indexed_at) VALUES `, rows); err != nil {
		return err
	}
	if err := insertIndexRows(ctx, tx, "INSERT INTO tags(workspace_id,name) VALUES ", tags); err != nil {
		return err
	}
	states, err := noteStates(ctx, tx, workspace)
	if err != nil {
		return err
	}
	tagIDs, err := rebuiltTagIDs(ctx, tx, workspace)
	if err != nil {
		return err
	}
	var relations, links [][]any
	for _, row := range notes {
		state, exists := states[row.Hash]
		if !exists {
			return service.ErrPathKey
		}
		for _, tag := range row.Note.Tags {
			id, found := tagIDs[tag]
			if !found {
				return service.ErrPathKey
			}
			relations = append(relations, []any{workspace, state.ID, id})
		}
		for _, link := range row.Note.Links {
			_, hash, err := codec.Key(link.Path)
			if err != nil {
				return err
			}
			links = append(links, []any{workspace, state.ID, hash[:], link.Text})
		}
	}
	if err := insertIndexRows(ctx, tx, "INSERT INTO note_tags(workspace_id,note_pk,tag_pk) VALUES ", relations); err != nil {
		return err
	}
	return insertIndexRows(ctx, tx, "INSERT INTO links(workspace_id,source_note_pk,target_path_key,target_text) VALUES ", links)
}

func rebuiltTagIDs(ctx context.Context, tx *sql.Tx, workspace string) (map[string]uint64, error) {
	rows, err := tx.QueryContext(ctx, "SELECT name,id FROM tags WHERE workspace_id=?", workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]uint64{}
	for rows.Next() {
		var name string
		var id uint64
		if err := rows.Scan(&name, &id); err != nil {
			return nil, err
		}
		result[name] = id
	}
	return result, rows.Err()
}

// Bound both bind count and payload. Metadata columns come from static SQL and
// all reconstructed content remains a bound parameter inside the caller's transaction.
func insertIndexRows(ctx context.Context, tx *sql.Tx, prefix string, rows [][]any) error {
	if len(rows) == 0 {
		return nil
	}
	const maxRows, maxBytes = 128, 4 << 20
	values := "(" + strings.Repeat("?,", len(rows[0])-1) + "?)"
	for len(rows) > 0 {
		var args []any
		size, count := 0, 0
		for _, row := range rows[:min(maxRows, len(rows))] {
			rowSize := len(row) * 16
			for _, value := range row {
				switch typed := value.(type) {
				case string:
					rowSize += len(typed)
				case []byte:
					rowSize += len(typed)
				}
			}
			if count > 0 && size+rowSize > maxBytes {
				break
			}
			size += rowSize
			count++
			args = append(args, row...)
		}
		if _, err := tx.ExecContext(ctx, prefix+strings.Repeat(values+",", count-1)+values, args...); err != nil {
			return err
		}
		rows = rows[count:]
	}
	return nil
}

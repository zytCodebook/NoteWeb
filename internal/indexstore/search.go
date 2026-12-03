package indexstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"devknowledge/internal/service"
)

func (s *Store) SearchPage(ctx context.Context, scopes []service.SearchScope, q service.SearchQuery, key service.SearchKey, limit int) ([]service.SearchCandidate, error) {
	tx, err := s.sql.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var args []any
	var filters []string
	for _, scope := range scopes {
		meta, err := readPathMeta(ctx, tx, scope.ID, false)
		if err != nil {
			return nil, err
		}
		if meta != scope.Metadata {
			continue
		}
		ready, err := projectionReady(ctx, tx, scope.ID, meta.Generation)
		if err != nil {
			return nil, err
		}
		if ready {
			if scope.Directory == "" {
				filters = append(filters, "n.workspace_id=?")
				args = append(args, scope.ID)
			} else {
				filters = append(filters, "(n.workspace_id=? AND LEFT(n.rel_path,CHAR_LENGTH(?))=? COLLATE utf8mb4_bin)")
				prefix := scope.Directory + "/"
				args = append(args, scope.ID, prefix, prefix)
			}
		}
	}
	if len(args) == 0 {
		return nil, nil
	}
	body := "n.body_text"
	if q.TagsOnly {
		body = "''"
	}
	var query strings.Builder
	query.WriteString(`SELECT n.workspace_id,n.path_key_hash,n.rel_path,n.content_hash,n.filename,n.title,` + body + `,
		COALESCE((SELECT JSON_ARRAYAGG(t.name) FROM note_tags nt JOIN tags t ON t.workspace_id=nt.workspace_id AND t.id=nt.tag_pk
		WHERE nt.workspace_id=n.workspace_id AND nt.note_pk=n.id),JSON_ARRAY()) FROM notes n WHERE (`)
	query.WriteString(strings.Join(filters, " OR ") + ")")
	if key.Workspace != "" {
		query.WriteString(" AND (n.workspace_id>? OR (n.workspace_id=? AND n.path_key_hash>?))")
		args = append(args, key.Workspace, key.Workspace, key.Hash[:])
	}
	if q.TagsOnly {
		query.WriteString(" AND EXISTS (SELECT 1 FROM note_tags nt WHERE nt.workspace_id=n.workspace_id AND nt.note_pk=n.id)")
	}
	for _, tag := range q.Tags {
		query.WriteString(` AND EXISTS(SELECT 1 FROM note_tags nt JOIN tags t ON t.workspace_id=nt.workspace_id AND t.id=nt.tag_pk
			WHERE nt.workspace_id=n.workspace_id AND nt.note_pk=n.id AND t.name=?)`)
		args = append(args, tag)
	}
	if q.Q != "" {
		query.WriteString(" AND (")
		if terms := service.SearchTerms(q.Q); len(terms) > 0 {
			query.WriteString("MATCH(n.title,n.body_text) AGAINST(? IN BOOLEAN MODE)>0 OR ")
			args = append(args, `"`+strings.Join(terms, " ")+`"`)
		}
		query.WriteString(`LOCATE(?,LOWER(n.filename) COLLATE utf8mb4_bin)>0 OR LOCATE(?,LOWER(n.title) COLLATE utf8mb4_bin)>0 OR
			LOCATE(?,LOWER(n.body_text) COLLATE utf8mb4_bin)>0 OR EXISTS(SELECT 1 FROM note_tags nt
			JOIN tags t ON t.workspace_id=nt.workspace_id AND t.id=nt.tag_pk WHERE nt.workspace_id=n.workspace_id AND nt.note_pk=n.id AND LOCATE(?,t.name)>0))`)
		args = append(args, q.Q, q.Q, q.Q, q.Q)
	}
	query.WriteString(" ORDER BY n.workspace_id,n.path_key_hash LIMIT ?")
	args = append(args, limit)
	rows, err := tx.QueryContext(ctx, query.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []service.SearchCandidate
	for rows.Next() {
		var row service.SearchCandidate
		var key, tags []byte
		if err := rows.Scan(&row.Key.Workspace, &key, &row.Path, &row.Revision, &row.Filename, &row.Title, &row.Body, &tags); err != nil {
			return nil, err
		}
		if len(key) != 32 {
			return nil, service.ErrPathKey
		}
		row.Key.Hash = [32]byte(key)
		if err := json.Unmarshal(tags, &row.Tags); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

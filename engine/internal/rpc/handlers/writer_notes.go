package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/devlikebear/linetta/engine/internal/rpc"
)

type writerNote struct {
	Project string `json:"project_id"`
	Key     string `json:"key"`
	Value   string `json:"value"`
}

func (n writerNote) valid() bool {
	if n.Key == "weekday" {
		return n.Value == "" || (len(n.Value) == 1 && n.Value >= "0" && n.Value <= "6")
	}
	kind, id, _ := strings.Cut(n.Key, ":")
	return (kind == "ledger" || kind == "fact" || kind == "version") && id != "" && len(id) <= 128 && utf8.RuneCountInString(n.Value) <= 240 && !strings.ContainsAny(n.Value, "\r\n")
}

func SetWriterNote(db *sql.DB) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var n writerNote
		if json.Unmarshal(params, &n) != nil || n.Project == "" || !n.valid() {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: "invalid writer note"}
		}
		kind, id, _ := strings.Cut(n.Key, ":")
		var result sql.Result
		var err error
		switch kind {
		case "weekday":
			result, err = db.ExecContext(ctx, "UPDATE projects SET story_weekday=? WHERE id=?", n.Value, n.Project)
		case "version":
			result, err = db.ExecContext(ctx, `UPDATE node_snapshots SET reason_note=? WHERE id=?
               AND node_id IN (SELECT id FROM nodes WHERE project_id=?)`, n.Value, id, n.Project)
		case "ledger":
			result, err = db.ExecContext(ctx, "UPDATE story_ledger SET reason_note=? WHERE id=? AND project_id=?", n.Value, id, n.Project)
		case "fact":
			result, err = db.ExecContext(ctx, "UPDATE fact_cards SET reason_note=? WHERE id=? AND project_id=?", n.Value, id, n.Project)
		}
		if err != nil {
			return nil, err
		}
		if count, err := result.RowsAffected(); err != nil {
			return nil, err
		} else if count != 1 {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: "writer note target not found"}
		}
		return json.RawMessage(`{"ok":true}`), nil
	}
}

func ListWriterNotes(db *sql.DB) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var n writerNote
		if json.Unmarshal(params, &n) != nil || n.Project == "" {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: errIDRequired}
		}
		rows, err := db.QueryContext(ctx, `
SELECT 'weekday', story_weekday FROM projects WHERE id=?1
UNION ALL SELECT 'ledger:' || id, reason_note FROM story_ledger WHERE project_id=?1 AND reason_note!=''
UNION ALL SELECT 'fact:' || id, reason_note FROM fact_cards WHERE project_id=?1 AND reason_note!=''
UNION ALL SELECT 'version:' || s.id, s.reason_note FROM node_snapshots s
JOIN nodes n ON n.id=s.node_id WHERE n.project_id=?1 AND s.reason_note!=''`, n.Project)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		notes := map[string]string{}
		for rows.Next() {
			var key, value string
			if err := rows.Scan(&key, &value); err != nil {
				return nil, err
			}
			notes[key] = value
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return json.Marshal(notes)
	}
}

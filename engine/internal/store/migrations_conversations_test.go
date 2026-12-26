package store

import (
	"context"
	"database/sql"
	"testing"
)

// The last mark is the only place an older library remembers a conversation
// ending. What follows it becomes a conversation, still open; the rest, and a
// work never started over, stay together under "".
func TestConversationsMigrationSplitsAtTheMark(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	applyThrough(t, db, 67)
	for _, statement := range []string{
		`INSERT INTO projects (id, title, genres, length_target, default_pov, created_at, updated_at) VALUES ('p', 't', '[]', 'long', '3rd', 1, 2), ('q', 't', '[]', 'long', '3rd', 1, 2)`,
		`INSERT INTO companion_messages (id, project_id, role, intent, content, created_at) VALUES
		 ('a', 'p', 'user', 'agent', '물음', 10), ('b', 'p', 'assistant', 'agent', '답', 10), ('old', 'p', 'user', 'chat', '1.0', 99),
		 ('c', 'p', 'user', 'agent', '새 물음', 11), ('d', 'p', 'assistant', 'agent', '새 답', 12),
		 ('e', 'q', 'user', 'agent', '다른 작품', 50)`,
		`INSERT INTO agent_history_marks (project_id, start_message_id, set_at) VALUES ('p', 'b', 11), ('q', 'gone', 11)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err := ApplyMigrations(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"a": "", "b": "", "old": "", "c": "b", "d": "b", "e": ""} {
		var got string
		if err := db.QueryRow(`SELECT conversation_id FROM companion_messages WHERE id = ?`, id).Scan(&got); err != nil || got != want {
			t.Errorf("%s is in %q (%v), want %q", id, got, err, want)
		}
	}
	var project, open string
	if err := db.QueryRow(`SELECT project_id, conversation_id FROM agent_open_conversations`).Scan(&project, &open); err != nil || project != "p" || open != "b" {
		t.Errorf("open = %q %q (%v)", project, open, err)
	}
}

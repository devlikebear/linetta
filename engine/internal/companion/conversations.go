package companion

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Conversation is one of a work's conversations with the built-in agent. The
// id "" is a real one: a work's first, and everything from before
// conversations were kept apart.
type Conversation struct {
	ID string
	// FirstPrompt and FirstReply are whole messages, for a list to name the
	// conversation by.
	FirstPrompt string
	FirstReply  string
	StartedAt   int64
	UpdatedAt   int64
}

// Conversations lists a work's conversations, the most recently used first.
func (r *HistoryRepo) Conversations(ctx context.Context, projectID string) ([]Conversation, error) {
	out := []Conversation{}
	if r == nil {
		return out, nil
	}
	const first = `COALESCE((SELECT m.content FROM companion_messages m
          WHERE m.project_id = ?1 AND m.conversation_id = c.id AND ` + searchableHistory + ` AND m.role = `
	const inOrder = ` ORDER BY m.created_at, m.rowid LIMIT 1), '')`
	rows, err := r.db.QueryContext(ctx, `
SELECT c.id, c.started, c.updated,
       `+first+`'user'`+inOrder+`,
       `+first+`'assistant'`+inOrder+`
  FROM (SELECT conversation_id AS id, MIN(created_at) AS started, MAX(created_at) AS updated, MAX(rowid) AS last
          FROM companion_messages
         WHERE project_id = ?1 AND intent = '`+HistoryAgentIntent+`'
         GROUP BY conversation_id) c
 ORDER BY c.updated DESC, c.last DESC`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var c Conversation
		if err := rows.Scan(&c.ID, &c.StartedAt, &c.UpdatedAt, &c.FirstPrompt, &c.FirstReply); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// HasConversation says whether a conversation has any message.
func (r *HistoryRepo) HasConversation(ctx context.Context, projectID, id string) (bool, error) {
	return r.anyConversation(ctx, projectID, id, `=`)
}

// HasOtherConversations says whether a work has messages outside one.
func (r *HistoryRepo) HasOtherConversations(ctx context.Context, projectID, id string) (bool, error) {
	return r.anyConversation(ctx, projectID, id, `<>`)
}

func (r *HistoryRepo) anyConversation(ctx context.Context, projectID, id, compare string) (bool, error) {
	if r == nil {
		return false, nil
	}
	var found bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(
SELECT 1 FROM companion_messages
 WHERE project_id = ? AND conversation_id `+compare+` ? AND intent = '`+HistoryAgentIntent+`')`, projectID, id).Scan(&found)
	return found, err
}

// RunConversation is the conversation a run's messages are in, and false before
// it has written any.
func (r *HistoryRepo) RunConversation(ctx context.Context, projectID, runID string) (string, bool, error) {
	if r == nil || runID == "" {
		return "", false, nil
	}
	return r.conversationID(ctx,
		`SELECT conversation_id FROM companion_messages WHERE run_id = ? AND project_id = ? LIMIT 1`, runID, projectID)
}

// OpenConversation is the conversation a work has open: the one last set, or
// the latest one used.
func (r *HistoryRepo) OpenConversation(ctx context.Context, projectID string) (string, error) {
	if r == nil {
		return "", nil
	}
	id, found, err := r.conversationID(ctx,
		`SELECT conversation_id FROM agent_open_conversations WHERE project_id = ?`, projectID)
	if err != nil || found {
		return id, err
	}
	id, _, err = r.conversationID(ctx, `
SELECT conversation_id FROM companion_messages
 WHERE project_id = ? AND intent = '`+HistoryAgentIntent+`'
 ORDER BY created_at DESC, rowid DESC LIMIT 1`, projectID)
	return id, err
}

func (r *HistoryRepo) conversationID(ctx context.Context, query string, args ...any) (string, bool, error) {
	var id string
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return id, err == nil, err
}

// SetOpenConversation makes a conversation the one a work has open. It may
// have no messages yet.
func (r *HistoryRepo) SetOpenConversation(ctx context.Context, projectID, id string, now int64) error {
	if r == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO agent_open_conversations (project_id, conversation_id, opened_at) VALUES (?, ?, ?)
ON CONFLICT(project_id) DO UPDATE SET conversation_id = excluded.conversation_id, opened_at = excluded.opened_at`,
		projectID, id, now)
	return err
}

// ForgetOpenConversation goes back to the latest conversation used.
func (r *HistoryRepo) ForgetOpenConversation(ctx context.Context, projectID string) error {
	if r == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM agent_open_conversations WHERE project_id = ?`, projectID)
	return err
}

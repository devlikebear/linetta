-- The built-in agent's messages now belong to conversations the writer can list,
-- reopen and delete. A work used to have one long conversation and a single
-- mark saying where it last started over.
--
-- '' is a work's first conversation, and everything from before this: where
-- earlier conversations ended was never kept, only the last mark. What follows
-- that mark becomes a conversation of its own, named after the marked message
-- so that every device splits a synced work the same way.
ALTER TABLE companion_messages ADD COLUMN conversation_id TEXT NOT NULL DEFAULT '';

UPDATE companion_messages AS m
   SET conversation_id = (SELECT start_message_id FROM agent_history_marks WHERE project_id = m.project_id)
 WHERE m.intent = 'agent'
   AND EXISTS (
     SELECT 1 FROM agent_history_marks k
       JOIN companion_messages s ON s.id = k.start_message_id AND s.project_id = k.project_id
      WHERE k.project_id = m.project_id
        AND (m.created_at, CASE m.role WHEN 'user' THEN 0 ELSE 1 END, m.rowid)
          > (s.created_at, CASE s.role WHEN 'user' THEN 0 ELSE 1 END, s.rowid));

CREATE INDEX idx_companion_messages_conversation
  ON companion_messages(project_id, conversation_id, created_at);

-- Which conversation a work has open on this device. It may have no messages
-- yet. A work without a row has its latest conversation open.
CREATE TABLE agent_open_conversations (
  project_id      TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
  conversation_id TEXT NOT NULL,
  opened_at       INTEGER NOT NULL
);

INSERT INTO agent_open_conversations (project_id, conversation_id, opened_at)
SELECT k.project_id, k.start_message_id, k.set_at
  FROM agent_history_marks k
  JOIN companion_messages s ON s.id = k.start_message_id AND s.project_id = k.project_id;

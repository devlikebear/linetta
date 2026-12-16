-- Style corrections: before/after examples of a fix the writer approved, kept
-- per work so the next brief can show a few of them. The text is copied at
-- proposal time, so editing the source scene later never changes an example.
-- node_id is informational and has no foreign key: an approved example
-- outlives the scene it came from.
CREATE TABLE style_corrections (
  id             TEXT PRIMARY KEY,
  project_id     TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  node_id        TEXT NOT NULL DEFAULT '',
  source_version INTEGER NOT NULL DEFAULT 0,
  before_text    TEXT NOT NULL,
  after_text     TEXT NOT NULL,
  reason         TEXT NOT NULL,
  scene_type     TEXT NOT NULL DEFAULT '',
  status         TEXT NOT NULL,
  author         TEXT NOT NULL,
  created_at     INTEGER NOT NULL,
  decided_at     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_style_corrections_project ON style_corrections(project_id, status);

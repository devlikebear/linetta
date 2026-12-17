-- Independent episode review status: how the latest review of each scene went,
-- against which version of its prose. This device's record only; the findings
-- themselves are continuity observations. A row is per scene (the newest run
-- wins); the display state "stale" is derived by comparing content_version
-- with the scene's current one, never stored.
CREATE TABLE episode_reviews (
  node_id         TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
  project_id      TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  run_id          TEXT NOT NULL,
  content_version INTEGER NOT NULL,
  status          TEXT NOT NULL,
  reason          TEXT NOT NULL DEFAULT '',
  findings        INTEGER NOT NULL DEFAULT 0,
  tool_calls      INTEGER NOT NULL DEFAULT 0,
  started_at      INTEGER NOT NULL,
  finished_at     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_episode_reviews_project ON episode_reviews(project_id);

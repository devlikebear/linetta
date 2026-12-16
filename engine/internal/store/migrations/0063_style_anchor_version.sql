-- Style anchor version: the anchor scene's content_version at the moment the
-- writer set (or changed) the anchor. Comparing it with the scene's current
-- content_version tells whether the anchor was edited after it was chosen, so
-- a comparison made against the old text is never presented as current.
-- This is the STYLE anchor (project_style_rules), not project_focus's anchor.
ALTER TABLE project_style_rules ADD COLUMN anchor_version INTEGER NOT NULL DEFAULT 0;

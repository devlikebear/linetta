-- How many passes in a row did not settle the scene's present words. A scene
-- that times out is still waiting, and without a count every later write paid
-- for the same pass again. Back to 0 when a pass finishes, and to 1 when the
-- words changed since the last one. Rows already here stand for one attempt.
ALTER TABLE scene_settlements ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
UPDATE scene_settlements SET attempts = 1 WHERE outcome <> 'done';

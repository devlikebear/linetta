-- Keep each note with its owner. History sync exclusions and retention apply
-- to a version's note just as they do to its manuscript.
ALTER TABLE node_snapshots ADD COLUMN reason_note TEXT NOT NULL DEFAULT '';
ALTER TABLE story_ledger ADD COLUMN reason_note TEXT NOT NULL DEFAULT '';
ALTER TABLE fact_cards ADD COLUMN reason_note TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN story_weekday TEXT NOT NULL DEFAULT ''
    CHECK (story_weekday IN ('', '0', '1', '2', '3', '4', '5', '6'));

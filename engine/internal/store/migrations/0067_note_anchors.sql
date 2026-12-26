-- A note used to keep its place only through a marker inside the scene's
-- document, and any write that replaced the document (an agent's rewrite) left
-- the note with nowhere to open from. It now names the words it is about, so
-- the editor finds them again in whatever text the scene has.
-- quote: the passage. Empty on a note from before this, until its scene is
--   next opened and the marker's sentence is taken.
-- prefix: the text just before the passage, to tell repeats of it apart.
-- paragraph: 1-based, numbered as style.Paragraphs numbers them; where to go
--   when the passage is gone.
-- resolved_at: when the writer ticked the note off, 0 while it is open.
-- An empty body with a quote is a highlight.
ALTER TABLE notes ADD COLUMN quote TEXT NOT NULL DEFAULT '';
ALTER TABLE notes ADD COLUMN prefix TEXT NOT NULL DEFAULT '';
ALTER TABLE notes ADD COLUMN paragraph INTEGER NOT NULL DEFAULT 0;
ALTER TABLE notes ADD COLUMN resolved_at INTEGER NOT NULL DEFAULT 0;

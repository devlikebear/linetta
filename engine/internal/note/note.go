package note

// Note is a margin note or, with an empty body, a highlight. It lives outside
// the scene's document and finds its place by the words it quotes.
type Note struct {
	ID     string `json:"id"`
	NodeID string `json:"node_id"`
	// Anchor is the document position a note was made at. Only notes from
	// before Quote rely on it, for their order.
	Anchor int    `json:"anchor"`
	Body   string `json:"body"`
	Position
	// ResolvedAt is when the writer ticked the note off, 0 while it is open.
	ResolvedAt int64 `json:"resolved_at"`
	CreatedAt  int64 `json:"created_at"`
}

// Position says where in the scene a note belongs.
type Position struct {
	Quote string `json:"quote"`
	// Prefix is the text just before Quote, to tell repeats of it apart.
	Prefix string `json:"prefix"`
	// Paragraph is 1-based, numbered as style.Paragraphs numbers them.
	Paragraph int `json:"paragraph"`
}

type NewInput struct {
	NodeID string `json:"node_id"`
	Anchor int    `json:"anchor"`
	Body   string `json:"body"`
	Position
	ResolvedAt int64 `json:"resolved_at"`
}

type UpdateInput struct {
	ID   string `json:"id"`
	Body string `json:"body"`
}

// Moved is where a note's passage stands after an edit.
type Moved struct {
	ID string `json:"id"`
	Position
}

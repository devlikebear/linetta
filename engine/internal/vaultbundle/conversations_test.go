package vaultbundle

import (
	"bytes"
	"testing"
)

func conversationOf(t *testing.T, bundle *Bundle, id string) string {
	t.Helper()
	dst := openLibrary(t)
	if err := apply(t, dst, bundle); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := dst.QueryRow(`SELECT conversation_id FROM companion_messages WHERE id = ?`, id).Scan(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

// Gaining the column is not an edit: a message in the first conversation is
// written the way an older version wrote it. Any other carries its id.
func TestConversationTravels(t *testing.T) {
	src := openLibrary(t)
	seedWork(t, src, workID)
	if part := export(t, src, t.TempDir(), workID).Parts["tables/companion_messages"]; bytes.Contains(part, []byte("conversation_id")) {
		t.Fatalf("part = %s", part)
	}
	execAll(t, src, `INSERT INTO companion_messages (id, project_id, role, intent, content, created_at, conversation_id) VALUES ('later', '`+workID+`', 'user', 'agent', '둘째 대화', 9, 'c2')`)
	if got := conversationOf(t, export(t, src, t.TempDir(), workID), "later"); got != "c2" {
		t.Fatalf("conversation = %q", got)
	}
}

// A bundle from before conversations is split at its mark, like the library
// was. One from since has marks nobody reads any more.
func TestOlderBundleIsSplitAtItsMark(t *testing.T) {
	src := openLibrary(t)
	seedWork(t, src, workID)
	execAll(t, src, `INSERT INTO companion_messages (id, project_id, role, intent, content, created_at) VALUES ('later', '`+workID+`', 'user', 'agent', '표시 뒤의 말', 9)`)
	bundle := export(t, src, t.TempDir(), workID)
	if got := conversationOf(t, bundle, "later"); got != "" {
		t.Fatalf("a current bundle was split: %q", got)
	}
	bundle.Manifest.SchemaVersion = conversationSchema - 1
	if got := conversationOf(t, bundle, "later"); got != workID+"-m1" {
		t.Fatalf("conversation = %q", got)
	}
	if got := conversationOf(t, bundle, workID+"-m1"); got != "" {
		t.Fatalf("the marked message moved to %q", got)
	}
}

import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createRef } from "react";
import { beforeAll, describe, expect, it, vi } from "vitest";

import { subscribeAppEvent } from "../../lib/appEvents";
import { I18nProvider } from "../../lib/i18n";
import type { Note } from "../../lib/types";
import type { SelectionActions } from "./SelectionNoteBar";
import { NoteMarkerExtension } from "./NoteMarkerExtension";
import { TiptapEditor, type TiptapHandle } from "./Tiptap";

const doc = (...paragraphs: string[]) => ({
  type: "doc",
  content: paragraphs.map((text) => ({ type: "paragraph", content: [{ type: "text", text }] })),
});
const note = (over: Partial<Note>): Note => ({
  id: "n1", node_id: "s", anchor: 0, body: "더 차갑게", quote: "남자가 고개를 들었다", prefix: "앉은", paragraph: 1,
  resolved_at: 0, created_at: 1, ...over,
});

async function open(initialDoc: object, notes: Note[], selectionActions?: SelectionActions) {
  const ref = createRef<TiptapHandle>();
  const onChange = vi.fn();
  const ui = (list: Note[]) => (
    <I18nProvider>
      <TiptapEditor ref={ref} initialDoc={initialDoc} onChange={onChange} notes={list} extensions={extensions} selectionActions={selectionActions} />
    </I18nProvider>
  );
  const view = render(ui(notes));
  await waitFor(() => expect(ref.current?.editor).toBeTruthy());
  return { ref, onChange, editor: ref.current!.editor!, container: view.container, show: (list: Note[]) => view.rerender(ui(list)) };
}
const extensions = [NoteMarkerExtension];

// The editor scrolls its cursor into view a frame after it opens, and jsdom has
// no layout to measure for that.
beforeAll(() => {
  const rect = new DOMRect(0, 0, 1, 24);
  for (const proto of [Range.prototype, Text.prototype]) {
    Object.defineProperty(proto, "getClientRects", { value: () => [rect], configurable: true });
    Object.defineProperty(proto, "getBoundingClientRect", { value: () => rect, configurable: true });
  }
});

describe("notes in the text", () => {
  it("colors the passage without touching the document", async () => {
    const { container, onChange, editor, show } = await open(doc("창가에 앉은 남자가 고개를 들었다."), [note({})]);
    expect(container.querySelector(".note-mark.has-note")).toHaveTextContent("남자가 고개를 들었다");
    expect(JSON.stringify(editor.getJSON())).not.toContain("n1");
    show([note({ body: "" })]);
    expect(container.querySelector(".note-mark")).not.toHaveClass("has-note");
    show([]);
    expect(container.querySelector(".note-mark")).toBeNull();
    expect(onChange).not.toHaveBeenCalled();
  });

  it("follows edits and reports the passage's new words", async () => {
    const { ref, editor } = await open(doc("창가에 앉은 남자가 고개를 들었다."), [note({})]);
    act(() => { editor.commands.insertContentAt(1, "그날, "); });
    const at = editor.state.doc.textContent.indexOf("고개") + 1;
    act(() => { editor.commands.insertContentAt(at, "천천히 "); });
    expect(ref.current!.notePositions()).toEqual([
      { id: "n1", quote: "남자가 천천히 고개를 들었다", prefix: "그날, 창가에 앉은", paragraph: 1 },
    ]);
  });

  it("says nothing of a passage that was deleted, so its last words are kept", async () => {
    const { ref, editor } = await open(doc("창가에 앉은 남자가 고개를 들었다.", "끝."), [note({})]);
    act(() => { editor.commands.deleteRange({ from: 1, to: 19 }); });
    expect(ref.current!.notePositions()).toEqual([]);
    expect(ref.current!.revealNote("n1")).toBe(false);
  });

  it("gives an older note the sentence its marker is in", async () => {
    const old = {
      type: "doc",
      content: [{ type: "paragraph", content: [
        { type: "text", text: "첫 문장. 둘째" }, { type: "noteMarker", attrs: { noteId: "n1" } }, { type: "text", text: " 문장." },
      ] }],
    };
    const { ref } = await open(old, [note({ quote: "", prefix: "", paragraph: 0 })]);
    expect(ref.current!.notePositions()).toEqual([{ id: "n1", quote: "둘째 문장.", prefix: "첫 문장.", paragraph: 1 }]);
  });

  it("opens a note on a click", async () => {
    const { container, editor } = await open(doc("창가에 앉은 남자가 고개를 들었다."), [note({})]);
    act(() => { editor.commands.setTextSelection(3); });
    const clicked = vi.fn();
    const stop = subscribeAppEvent("linetta:note-click", clicked);
    container.querySelector<HTMLElement>(".note-mark")!.click();
    stop();
    expect(clicked).toHaveBeenCalledWith(expect.objectContaining({ noteId: "n1" }));
  });

  it("hands the picked-out words to an action without moving the selection", async () => {
    const factCheck = vi.fn();
    const { container, editor } = await open(doc("창가에 앉은 남자가 고개를 들었다."), [], { factCheck });
    const text = container.querySelector(".ProseMirror p")!;
    fireEvent.pointerDown(text, { button: 0 });
    act(() => { editor.commands.setTextSelection({ from: 1, to: 4 }); });
    fireEvent.pointerUp(text);

    const button = await screen.findByRole("button", { name: "팩트 체크" });
    fireEvent.pointerDown(button);
    fireEvent.mouseDown(button);
    fireEvent.click(button);
    expect(factCheck).toHaveBeenCalledWith({ from: 1, to: 4, text: "창가에" });
  });
});

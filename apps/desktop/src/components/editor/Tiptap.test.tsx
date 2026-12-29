import { act, fireEvent, render, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createRef } from "react";
import { describe, expect, it, vi } from "vitest";
import { buildMentionExtension } from "./MentionExtension";
import { TiptapEditor, type TiptapHandle } from "./Tiptap";

const emptyDoc = {
  type: "doc",
  content: [{ type: "paragraph" }],
};

const textDoc = {
  type: "doc",
  content: [{ type: "paragraph", content: [{ type: "text", text: "비 온 뒤 흙냄새가 났다." }] }],
};

const rect = {
  x: 0,
  y: 0,
  width: 1,
  height: 24,
  top: 0,
  right: 1,
  bottom: 24,
  left: 0,
  toJSON: () => ({}),
} as DOMRect;

function rectList(): DOMRectList {
  const list = [rect] as unknown as DOMRectList;
  Object.defineProperty(list, "item", {
    value: (index: number) => list[index] ?? null,
  });
  return list;
}

const mentionDoc = {
  type: "doc",
  content: [{
    type: "paragraph",
    content: [
      { type: "text", text: "그날 " },
      { type: "mention", attrs: { id: "ent-1", label: "민호" } },
      { type: "text", text: "는 웃었다." },
    ],
  }],
};

describe("TiptapEditor", () => {
  it("switches between reading and editing in place, without reporting a change", async () => {
    const ref = createRef<TiptapHandle>();
    const onChange = vi.fn();
    const props = { ref, initialDoc: textDoc, onChange };
    const { rerender } = render(<TiptapEditor {...props} />);
    await waitFor(() => expect(ref.current?.editor).toBeTruthy());
    const editor = ref.current!.editor!;
    act(() => { editor.commands.setTextSelection(3); });

    rerender(<TiptapEditor {...props} readOnly />);
    expect(editor.isEditable).toBe(false);
    // Closing a panel asks for focus; while reading that must not move anything.
    act(() => ref.current!.focus());
    expect(ref.current!.getSelection()).toEqual({ from: 3, to: 3 });

    rerender(<TiptapEditor {...props} />);
    expect(ref.current!.editor).toBe(editor);
    expect(editor.isEditable).toBe(true);
    expect(ref.current!.getSelection()).toEqual({ from: 3, to: 3 });
    expect(onChange).not.toHaveBeenCalled();
  });

  it("keeps a doc it cannot read locked when editing is switched on", async () => {
    const ref = createRef<TiptapHandle>();
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const { rerender } = render(<TiptapEditor ref={ref} initialDoc={mentionDoc} onChange={vi.fn()} readOnly />);
    await waitFor(() => expect(ref.current?.editor).toBeTruthy());
    warn.mockRestore();
    rerender(<TiptapEditor ref={ref} initialDoc={mentionDoc} onChange={vi.fn()} />);
    expect(ref.current!.editor!.isEditable).toBe(false);
  });

  // Tiptap opens a doc with an unknown node type as an empty paragraph. If the
  // editor then saved, the scene would be overwritten with nothing.
  it("holds a doc it cannot read read-only and never reports the empty fallback", async () => {
    const ref = createRef<TiptapHandle>();
    const onChange = vi.fn();
    const onCharCount = vi.fn();
    const onManualSave = vi.fn();
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const { getByRole } = render(
      <TiptapEditor
        ref={ref}
        initialDoc={mentionDoc}
        onChange={onChange}
        onCharCount={onCharCount}
        onManualSave={onManualSave}
        contentErrorNotice="읽지 못하는 내용"
      />,
    );
    await waitFor(() => expect(ref.current?.editor).toBeTruthy());
    warn.mockRestore();
    const editor = ref.current!.editor!;

    expect(editor.isEditable).toBe(false);
    expect(getByRole("alert")).toHaveTextContent("읽지 못하는 내용");
    expect(ref.current!.getDoc()).toBe(mentionDoc);
    expect(onCharCount).toHaveBeenLastCalledWith("그날 민호는 웃었다.".length);

    act(() => {
      editor.commands.insertContent("!");
    });
    fireEvent.keyDown(window, { key: "s", metaKey: true, ctrlKey: true });

    expect(onChange).not.toHaveBeenCalled();
    expect(onManualSave).not.toHaveBeenCalled();
    expect(ref.current!.getDoc()).toBe(mentionDoc);
    expect(ref.current!.replaceAllMatches("그날", "그 밤")).toBeNull();
  });

  it("opens a doc its extensions define as usual", async () => {
    const ref = createRef<TiptapHandle>();
    const onChange = vi.fn();
    const { queryByRole } = render(
      <TiptapEditor
        ref={ref}
        initialDoc={mentionDoc}
        onChange={onChange}
        extensions={[buildMentionExtension({ search: async () => [], onStateChange: () => {} })]}
        contentErrorNotice="읽지 못하는 내용"
      />,
    );
    await waitFor(() => expect(ref.current?.editor).toBeTruthy());

    expect(ref.current!.editor!.isEditable).toBe(true);
    expect(queryByRole("alert")).toBeNull();
    act(() => {
      ref.current!.editor!.commands.insertContent("!");
    });
    expect(JSON.stringify(onChange.mock.lastCall![0])).toContain("\"mention\"");
  });

  it("marks an empty focused editor so the visible caret affordance can render", async () => {
    const user = userEvent.setup();
    const { container } = render(<TiptapEditor initialDoc={emptyDoc} onChange={vi.fn()} />);

    const wrap = container.querySelector(".tiptap-wrap");
    const editor = container.querySelector(".ProseMirror") as HTMLElement | null;
    expect(editor).toBeTruthy();
    Object.defineProperty(document, "elementFromPoint", {
      value: () => editor,
      configurable: true,
    });
    Object.defineProperty(HTMLElement.prototype, "getClientRects", {
      value: () => rectList(),
      configurable: true,
    });
    Object.defineProperty(Text.prototype, "getClientRects", {
      value: () => rectList(),
      configurable: true,
    });
    Object.defineProperty(Range.prototype, "getClientRects", {
      value: () => rectList(),
      configurable: true,
    });
    Object.defineProperty(Range.prototype, "getBoundingClientRect", {
      value: () => rect,
      configurable: true,
    });
    Object.defineProperty(window, "scrollBy", {
      value: vi.fn(),
      configurable: true,
    });

    await user.click(editor!);

    await waitFor(() => expect(wrap).toHaveClass("empty-focused"));

    await user.type(editor!, "a");

    await waitFor(() => expect(wrap).not.toHaveClass("empty-focused"));
  });

  it("emits selected text details from the editor context menu", async () => {
    const ref = createRef<TiptapHandle>();
    const onSelectionContextMenu = vi.fn();
    const { container } = render(
      <TiptapEditor
        ref={ref}
        initialDoc={textDoc}
        onChange={vi.fn()}
        onSelectionContextMenu={onSelectionContextMenu}
      />,
    );
    await waitFor(() => expect(ref.current?.editor).toBeTruthy());

    act(() => {
      ref.current?.setSelection({ from: 1, to: 8 });
    });
    fireEvent.contextMenu(container.querySelector(".ProseMirror")!);

    expect(onSelectionContextMenu).toHaveBeenCalledWith(
      expect.anything(),
      expect.objectContaining({ kind: "selection", from: 1, to: 8, text: expect.stringContaining("비 온 뒤") }),
    );
  });

  it("emits cursor details from the editor context menu for an empty selection", async () => {
    const ref = createRef<TiptapHandle>();
    const onSelectionContextMenu = vi.fn();
    const { container } = render(
      <TiptapEditor
        ref={ref}
        initialDoc={textDoc}
        onChange={vi.fn()}
        onSelectionContextMenu={onSelectionContextMenu}
      />,
    );
    await waitFor(() => expect(ref.current?.editor).toBeTruthy());

    act(() => {
      ref.current?.setSelection({ from: 1, to: 1 });
    });
    fireEvent.contextMenu(container.querySelector(".ProseMirror")!);

    expect(onSelectionContextMenu).toHaveBeenCalledWith(
      expect.anything(),
      expect.objectContaining({ kind: "cursor", from: 1, to: 1, text: "" }),
    );
  });

  it("finds and navigates text matches in the current scene", async () => {
    const ref = createRef<TiptapHandle>();
    render(<TiptapEditor ref={ref} initialDoc={{
      type: "doc",
      content: [{ type: "paragraph", content: [{ type: "text", text: "민호는 웃었다. 민호는 고개를 들었다." }] }],
    }} onChange={vi.fn()} />);
    await waitFor(() => expect(ref.current?.editor).toBeTruthy());

    let result: { count: number; activeIndex: number } | undefined;
    act(() => {
      result = ref.current?.findText("민호");
    });
    expect(result).toEqual({ count: 2, activeIndex: 0 });
    expect(ref.current?.getSelection()).toEqual({ from: 1, to: 3 });

    act(() => {
      ref.current?.nextMatch();
    });
    expect(ref.current?.getSelection()).toEqual({ from: 10, to: 12 });

    act(() => {
      ref.current?.prevMatch();
    });
    expect(ref.current?.getSelection()).toEqual({ from: 1, to: 3 });
  });

  it("can count text matches without moving the editor selection", async () => {
    const ref = createRef<TiptapHandle>();
    const { container } = render(<TiptapEditor ref={ref} initialDoc={{
      type: "doc",
      content: [{ type: "paragraph", content: [{ type: "text", text: "민호는 웃었다. 민호는 고개를 들었다." }] }],
    }} onChange={vi.fn()} />);
    await waitFor(() => expect(ref.current?.editor).toBeTruthy());

    act(() => {
      ref.current?.setSelection({ from: 1, to: 1 });
    });

    let result: { count: number; activeIndex: number } | undefined;
    act(() => {
      result = ref.current?.findText("민호", { select: false });
    });

    expect(result).toEqual({ count: 2, activeIndex: 0 });
    expect(ref.current?.getSelection()).toEqual({ from: 1, to: 1 });
    expect(container.querySelectorAll(".tiptap-search-match")).toHaveLength(2);
    expect(container.querySelectorAll(".tiptap-search-match-active")).toHaveLength(1);
  });

  it("clears text match highlights when the query is empty", async () => {
    const ref = createRef<TiptapHandle>();
    const { container } = render(<TiptapEditor ref={ref} initialDoc={{
      type: "doc",
      content: [{ type: "paragraph", content: [{ type: "text", text: "민호는 웃었다. 민호는 고개를 들었다." }] }],
    }} onChange={vi.fn()} />);
    await waitFor(() => expect(ref.current?.editor).toBeTruthy());

    act(() => {
      ref.current?.findText("민호", { select: false });
    });
    expect(container.querySelectorAll(".tiptap-search-match")).toHaveLength(2);

    act(() => {
      ref.current?.findText("", { select: false });
    });
    expect(container.querySelectorAll(".tiptap-search-match")).toHaveLength(0);
  });

  it("replaces the active match and all matches in the current scene", async () => {
    const ref = createRef<TiptapHandle>();
    const onChange = vi.fn();
    render(<TiptapEditor ref={ref} initialDoc={{
      type: "doc",
      content: [{ type: "paragraph", content: [{ type: "text", text: "민호는 민호의 시계를 보았다." }] }],
    }} onChange={onChange} />);
    await waitFor(() => expect(ref.current?.editor).toBeTruthy());

    act(() => {
      ref.current?.findText("민호");
      ref.current?.replaceActiveMatch("민준");
    });
    await waitFor(() => expect(onChange).toHaveBeenCalled());
    expect(ref.current?.editor?.state.doc.textContent).toBe("민준는 민호의 시계를 보았다.");

    act(() => {
      ref.current?.replaceAllMatches("민호", "민준");
    });
    await waitFor(() => expect(ref.current?.editor?.state.doc.textContent).toBe("민준는 민준의 시계를 보았다."));
  });

  it("keeps freshly typed text when focus mode is toggled on and off (#103)", async () => {
    const ref = createRef<TiptapHandle>();
    const initialDoc = {
      type: "doc",
      content: [{ type: "paragraph", content: [{ type: "text", text: "처음 원고" }] }],
    };

    const { rerender } = render(
      <TiptapEditor ref={ref} initialDoc={initialDoc} onChange={vi.fn()} focus={false} />,
    );
    await waitFor(() => expect(ref.current?.editor).toBeTruthy());

    // Insert deterministically via editor commands rather than user-event
    // (which depends on real DOM focus/selection timing and races with the
    // editor's own `autofocus: "end"`), so this reliably reproduces "type,
    // then toggle focus" regardless of run order.
    act(() => {
      ref.current?.editor?.commands.insertContentAt(1, "새로 쓴 문장. ");
    });
    expect(ref.current?.editor?.state.doc.textContent).toBe("새로 쓴 문장. 처음 원고");

    // Toggling `focus` with the SAME `initialDoc` prop must not resurrect the
    // stale prop over the live, just-typed document.
    rerender(<TiptapEditor ref={ref} initialDoc={initialDoc} onChange={vi.fn()} focus={true} />);
    expect(ref.current?.editor?.state.doc.textContent).toBe("새로 쓴 문장. 처음 원고");

    rerender(<TiptapEditor ref={ref} initialDoc={initialDoc} onChange={vi.fn()} focus={false} />);
    expect(ref.current?.editor?.state.doc.textContent).toBe("새로 쓴 문장. 처음 원고");
  });
});

describe("TiptapEditor revealParagraph", () => {
  // Paragraph 2 holds the quote across two marks; the blank paragraph between
  // 1 and 2 does not count, as in the engine's numbering.
  const citedDoc = {
    type: "doc",
    content: [
      { type: "paragraph", content: [{ type: "text", text: "비가 내렸다." }] },
      { type: "paragraph" },
      {
        type: "paragraph",
        content: [
          { type: "text", text: "수아는 " },
          { type: "text", marks: [{ type: "bold" }], text: "은빛" },
          { type: "text", text: " 열쇠를 쥐었다." },
        ],
      },
      { type: "paragraph", content: [{ type: "text", text: "마지막 문단." }] },
    ],
  };

  async function mount(onReady?: () => void) {
    const ref = createRef<TiptapHandle>();
    const view = render(<TiptapEditor ref={ref} initialDoc={citedDoc} onChange={vi.fn()} onReady={onReady} />);
    await waitFor(() => expect(ref.current?.editor).toBeTruthy());
    return { ref, container: view.container };
  }

  it("tells the parent when the handle can be used", async () => {
    const onReady = vi.fn();
    await mount(onReady);
    expect(onReady).toHaveBeenCalledTimes(1);
  });

  it("reveals from onReady after the editor's own autofocus, which would move the cursor to the end", async () => {
    const ref = createRef<TiptapHandle>();
    let result: string | undefined;
    render(
      <TiptapEditor
        ref={ref}
        initialDoc={citedDoc}
        onChange={vi.fn()}
        onReady={() => {
          result = ref.current?.revealParagraph(3, 3, "마지막 문단");
        }}
      />,
    );
    await waitFor(() => expect(result).toBe("quote"));
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
    const selection = ref.current!.getSelection()!;
    expect(ref.current!.editor!.state.doc.textBetween(selection.from, selection.from + 3)).toBe("마지막");
  });

  it("lights the quote across mark boundaries, puts the cursor there, and lets it fade", async () => {
    const { ref, container } = await mount();
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      let result: string | undefined;
      act(() => {
        result = ref.current?.revealParagraph(2, 2, "은빛  열쇠를");
      });
      expect(result).toBe("quote");
      const lit = [...container.querySelectorAll(".tiptap-reveal-quote")].map((el) => el.textContent).join("");
      expect(lit).toBe("은빛 열쇠를");
      const selection = ref.current!.getSelection()!;
      expect(ref.current!.editor!.state.doc.textBetween(selection.from, selection.from + 2)).toBe("은빛");

      act(() => {
        vi.advanceTimersByTime(3000);
      });
      expect(container.querySelector(".tiptap-reveal")).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("finds the quote elsewhere in the scene when its paragraph number moved", async () => {
    const { ref, container } = await mount();
    let result: string | undefined;
    act(() => {
      result = ref.current?.revealParagraph(1, 1, "마지막 문단");
    });
    expect(result).toBe("quote");
    expect(container.querySelector(".tiptap-reveal-quote")?.textContent).toBe("마지막 문단");
  });

  it("lights the cited paragraphs when the quote is gone", async () => {
    const { ref, container } = await mount();
    let result: string | undefined;
    act(() => {
      result = ref.current?.revealParagraph(2, 3, "지워진 문장");
    });
    expect(result).toBe("paragraph");
    const lit = [...container.querySelectorAll(".tiptap-reveal-paragraph")].map((el) => el.textContent).join("|");
    expect(lit).toContain("수아는");
    expect(lit).toContain("마지막 문단.");
    expect(lit).not.toContain("비가 내렸다.");
  });

  it("reports a paragraph the scene no longer has", async () => {
    const { ref, container } = await mount();
    let result: string | undefined;
    act(() => {
      result = ref.current?.revealParagraph(9, 9, "없는 문장");
    });
    expect(result).toBe("missing");
    expect(container.querySelector(".tiptap-reveal")).toBeNull();
  });
});

describe("TiptapEditor positionKey", () => {
  const scene = (...texts: string[]) => ({
    type: "doc",
    content: texts.map((text) => ({ type: "paragraph", content: [{ type: "text", text }] })),
  });

  async function open(key: string, doc: object) {
    const ref = createRef<TiptapHandle>();
    const onReady = vi.fn();
    const view = render(<TiptapEditor ref={ref} positionKey={key} initialDoc={doc} onChange={vi.fn()} onReady={onReady} />);
    await waitFor(() => expect(onReady).toHaveBeenCalled());
    return { ref, unmount: view.unmount };
  }

  const textAfterCursor = (ref: React.RefObject<TiptapHandle | null>) => {
    const { doc, selection } = ref.current!.editor!.state;
    return doc.textBetween(selection.from, selection.$from.end());
  };

  it("returns the cursor to its sentence after the scene is reopened on an agent's version", async () => {
    window.localStorage.clear();
    const first = await open("scene-1", scene("하나.", "둘 문장.", "셋."));
    // Never opened here before: ready to go on writing at the end.
    expect(textAfterCursor(first.ref)).toBe("");
    fireEvent.pointerDown(window);
    act(() => first.ref.current!.setSelection({ from: 8, to: 8 }));
    expect(textAfterCursor(first.ref)).toBe("문장.");
    await act(() => new Promise((resolve) => setTimeout(resolve, 50)));
    first.unmount();

    const other = await open("scene-2", scene("다른 화."));
    expect(textAfterCursor(other.ref)).toBe("");
    other.unmount();

    const again = await open("scene-1", scene("새 문단.", "하나.", "둘 문장.", "셋."));
    expect(textAfterCursor(again.ref)).toBe("문장.");
  });

  it("takes up the place another editor left the scene at once it is no longer paused", async () => {
    window.localStorage.clear();
    const doc = scene("하나.", "둘 문장.", "셋.");
    const ref = createRef<TiptapHandle>();
    const workspace = (zen: boolean) => (
      <TiptapEditor ref={ref} positionKey="scene-1" positionPaused={zen} initialDoc={doc} onChange={vi.fn()} />
    );
    const { rerender } = render(workspace(false));
    await waitFor(() => expect(ref.current?.editor?.isInitialized).toBe(true));
    rerender(workspace(true));

    const zen = await open("scene-1", doc);
    fireEvent.pointerDown(window);
    act(() => zen.ref.current!.setSelection({ from: 8, to: 8 }));
    await act(() => new Promise((resolve) => setTimeout(resolve, 50)));
    expect(textAfterCursor(ref)).toBe("");
    zen.unmount();

    rerender(workspace(false));
    expect(textAfterCursor(ref)).toBe("문장.");
  });
});

describe("TiptapEditor initialDoc", () => {
  it("shows a new doc of the same length", async () => {
    const ref = createRef<TiptapHandle>();
    const doc = (text: string) => ({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text }] }] });
    const { rerender } = render(<TiptapEditor ref={ref} initialDoc={doc("문단")} onChange={vi.fn()} />);
    await waitFor(() => expect(ref.current?.editor).toBeTruthy());
    rerender(<TiptapEditor ref={ref} initialDoc={doc("문장")} onChange={vi.fn()} />);
    await waitFor(() => expect(JSON.stringify(ref.current?.getDoc())).toContain("문장"));
  });
});

import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { I18nProvider } from "../lib/i18n";
import type { Note } from "../lib/types";

vi.mock("../lib/rpc", () => ({ settings: { get: vi.fn().mockResolvedValue({ language: "ko" }) } }));

import { NotesView } from "./NotesView";

const note = (id: string, over: Partial<Note>): Note => ({
  id, node_id: "a", anchor: 0, body: "", quote: "", prefix: "", paragraph: 1, resolved_at: 0, created_at: 1, ...over,
});
const notes = [
  note("late", { node_id: "b", body: "2화 메모" }),
  note("second", { quote: "뒤 문장", paragraph: 9 }),
  note("first", { quote: "앞 문장", body: "고칠 것", paragraph: 2 }),
  note("done", { body: "끝낸 것", resolved_at: 5 }),
];

function open() {
  const props = { onOpen: vi.fn(), onResolve: vi.fn(), onDelete: vi.fn() };
  render(
    <I18nProvider>
      <NotesView notes={notes} scenes={[{ id: "a", label: "1화" }, { id: "b", label: "2화" }]} {...props} />
    </I18nProvider>,
  );
  return props;
}

describe("NotesView", () => {
  it("lists open notes in reading order and goes to one", async () => {
    const { onOpen } = open();
    await screen.findByText("열린 메모 3");
    const list = screen.getByTestId("notes-view").textContent!;
    expect(["1화", "앞 문장", "고칠 것", "뒤 문장", "2화", "2화 메모"].map((s) => list.indexOf(s)))
      .toEqual([...["1화", "앞 문장", "고칠 것", "뒤 문장", "2화", "2화 메모"].map((s) => list.indexOf(s))].sort((x, y) => x - y));
    expect(list).not.toContain("끝낸 것");
    await userEvent.click(screen.getByText("앞 문장"));
    expect(onOpen).toHaveBeenCalledWith(notes[2]);
  });

  it("ticks notes off and brings them back", async () => {
    const { onResolve } = open();
    await userEvent.click((await screen.findAllByRole("button", { name: "완료" }))[0]);
    expect(onResolve).toHaveBeenLastCalledWith(notes[2], true);
    await userEvent.click(screen.getByText("완료 1"));
    await userEvent.click(screen.getByRole("button", { name: "다시 열기" }));
    expect(onResolve).toHaveBeenLastCalledWith(notes[3], false);
  });
});

import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { I18nProvider } from "../lib/i18n";

vi.mock("../lib/rpc", () => ({ settings: { get: vi.fn().mockResolvedValue({ language: "ko" }) } }));

import { NotePopover } from "./NotePopover";

const onSave = vi.fn();
const onClose = vi.fn();
function open(over: Partial<Parameters<typeof NotePopover>[0]> = {}) {
  render(
    <I18nProvider>
      <NotePopover body="" rect={new DOMRect(0, 0, 0, 20)} mode="edit" onSave={onSave} onClose={onClose} {...over} />
      <p>본문</p>
    </I18nProvider>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  onSave.mockResolvedValue(undefined);
});

describe("NotePopover", () => {
  it("saves a new passage with no words as a highlight", async () => {
    open({ isNew: true });
    expect(screen.getByRole("textbox")).toHaveFocus();
    await userEvent.click(await screen.findByRole("button", { name: "저장" }));
    expect(onSave).toHaveBeenCalledWith("");
    await waitFor(() => expect(onClose).toHaveBeenCalled());
  });

  it("keeps what was written when the writer clicks elsewhere", async () => {
    open({ isNew: true });
    await userEvent.type(screen.getByRole("textbox"), "더 차갑게");
    fireEvent.mouseDown(screen.getByText("본문"));
    await waitFor(() => expect(onSave).toHaveBeenCalledWith("더 차갑게"));
  });

  it("leaves nothing behind when nothing was written, or on Escape", async () => {
    open({ isNew: true });
    fireEvent.mouseDown(screen.getByText("본문"));
    expect(onClose).toHaveBeenCalledTimes(1);
    await userEvent.type(screen.getByRole("textbox"), "버릴 말{Escape}");
    expect(onSave).not.toHaveBeenCalled();
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it("stays open with the words when saving fails", async () => {
    onSave.mockRejectedValue(new Error("no"));
    open({ body: "전", onDelete: vi.fn() });
    await userEvent.type(screen.getByRole("textbox"), " 후");
    await userEvent.click(screen.getByRole("button", { name: "저장" }));
    await waitFor(() => expect(screen.getByRole("textbox")).toBeEnabled());
    expect(screen.getByRole("textbox")).toHaveValue("전 후");
    expect(onClose).not.toHaveBeenCalled();
  });
});

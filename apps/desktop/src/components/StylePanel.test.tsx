import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { I18nProvider } from "../lib/i18n";
import { StyleRow } from "./StylePanel";

const mocks = vi.hoisted(() => ({
  listeners: new Map<string, (e: { payload: unknown }) => void>(),
  getDraft: vi.fn(),
  getRules: vi.fn(),
}));
vi.mock("@tauri-apps/api/event", () => ({ listen: (name: string, cb: (e: { payload: unknown }) => void) => {
  mocks.listeners.set(name, cb); return Promise.resolve(() => mocks.listeners.delete(name));
} }));
vi.mock("../lib/rpc", () => ({
  settings: { get: vi.fn().mockResolvedValue({ language: "ko" }) },
  style: { getDraft: mocks.getDraft, getRules: mocks.getRules },
}));

describe("StyleRow", () => {
  beforeEach(() => { vi.clearAllMocks(); mocks.getDraft.mockResolvedValue({ pending: false }); });
  const row = (visible: boolean, onOpen = vi.fn()) => <I18nProvider><StyleRow projectId="p" visible={visible} onOpen={onOpen} /></I18nProvider>;

  it("asks nothing while its tab is out of view, and never for the rules", async () => {
    const { rerender } = render(row(false));
    await act(async () => {});
    expect(mocks.getDraft).not.toHaveBeenCalled();
    rerender(row(true));
    await waitFor(() => expect(mocks.getDraft).toHaveBeenCalledTimes(1));
    expect(mocks.getRules).not.toHaveBeenCalled();
  });

  it("marks a proposed style that waits for the writer, also one that arrives later", async () => {
    const onOpen = vi.fn();
    render(row(true, onOpen));
    await act(async () => {});
    expect(screen.getByTestId("open-style").textContent).toBe("문체");
    mocks.getDraft.mockResolvedValue({ pending: true });
    act(() => mocks.listeners.get("mcp-changed")?.({ payload: { project_id: "p", tool: "linetta_propose_style_profile" } }));
    await waitFor(() => expect(screen.getByTestId("open-style").textContent).not.toBe("문체"));
    await userEvent.click(screen.getByTestId("open-style"));
    expect(onOpen).toHaveBeenCalled();
  });
});

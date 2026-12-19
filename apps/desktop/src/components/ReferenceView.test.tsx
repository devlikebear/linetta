import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ComponentProps } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { I18nProvider } from "../lib/i18n";

const mocks = vi.hoisted(() => ({
  settingsGet: vi.fn(),
  get: vi.fn(),
  listeners: new Map<string, (e: { payload: unknown }) => void>(),
}));
vi.mock("../lib/rpc", () => ({ settings: { get: mocks.settingsGet }, nodes: { get: mocks.get } }));
vi.mock("@tauri-apps/api/event", () => ({
  listen: (name: string, cb: (e: { payload: unknown }) => void) => {
    mocks.listeners.set(name, cb);
    return Promise.resolve(() => mocks.listeners.delete(name));
  },
}));

import { ReferenceView } from "./ReferenceView";

const scenes = [{ id: "a", label: "1화" }, { id: "b", label: "2화" }];
const extensions: never[] = [];
type Props = ComponentProps<typeof ReferenceView>;

function view(over: Partial<Props> = {}) {
  const props: Props = {
    scenes, nodeId: "a", currentNodeId: "b", savedAt: null, flush: vi.fn().mockResolvedValue(undefined), extensions,
    onSelect: vi.fn(), onOpen: vi.fn(), onMentionDoubleClick: vi.fn(), ...over,
  };
  return { props, ui: <I18nProvider><ReferenceView {...props} /></I18nProvider> };
}

function scene(text: string, version: number) {
  return (id: string) => Promise.resolve({
    id, content_version: version,
    content_doc: JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: `${id} ${text}` }] }] }),
  });
}

beforeEach(() => {
  vi.clearAllMocks();
  mocks.settingsGet.mockResolvedValue({ language: "ko" });
  mocks.get.mockImplementation(scene("본문", 1));
});

describe("ReferenceView", () => {
  it("shows the scene as text that cannot be edited", async () => {
    const { ui, props } = view();
    const { container } = render(ui);
    expect(await screen.findByText("a 본문")).toBeInTheDocument();
    expect(container.querySelector(".ProseMirror")).toHaveAttribute("contenteditable", "false");
    // The scene may be the one the writer has only just left.
    expect(props.flush).toHaveBeenCalledTimes(1);
  });

  it("stays on its scene when the manuscript moves, and picks another on request", async () => {
    const { ui, props } = view();
    const { rerender } = render(ui);
    await screen.findByText("a 본문");
    rerender(view({ ...props, currentNodeId: "a" }).ui);
    expect(screen.getByText("a 본문")).toBeInTheDocument();
    await userEvent.selectOptions(screen.getByTestId("reference-select"), "b");
    expect(props.onSelect).toHaveBeenCalledWith("b");
  });

  it("follows an agent's change to the scene it shows", async () => {
    render(view().ui);
    await screen.findByText("a 본문");
    mocks.get.mockImplementation(scene("고친 본문", 2));
    act(() => mocks.listeners.get("mcp-changed")?.({ payload: { node_ids: ["a"] } }));
    expect(await screen.findByText("a 고친 본문")).toBeInTheDocument();
  });

  it("says so when its scene was deleted", async () => {
    render(view({ nodeId: "gone" }).ui);
    expect(await screen.findByText(/장면이 삭제됐습니다/)).toBeInTheDocument();
    await waitFor(() => expect(mocks.get).not.toHaveBeenCalled());
  });
});

import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ComponentProps } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { I18nProvider } from "../lib/i18n";

const mocks = vi.hoisted(() => ({
  settingsGet: vi.fn(),
  listForNode: vi.fn(),
  compareCurrent: vi.fn(),
  restore: vi.fn(),
}));
vi.mock("../lib/rpc", () => ({
  settings: { get: mocks.settingsGet },
  snapshots: { listForNode: mocks.listForNode, compareCurrent: mocks.compareCurrent, restore: mocks.restore },
}));

import { HistoryView } from "./HistoryView";

const NOW = ["첫 문단", "설화는 문을 벌컥 열었다", "끝 문단"];
const BEFORE: Record<string, string[]> = {
  same: NOW,
  agent: ["첫 문단", "설화는 문을 천천히 열었다", "끝 문단"],
  old: ["첫 문단"],
};

type Props = ComponentProps<typeof HistoryView>;

function view(over: Partial<Props> = {}) {
  const props: Props = {
    nodeId: "n1", versionsKey: "1", savedAt: null, request: null,
    flush: vi.fn().mockResolvedValue(undefined), confirm: vi.fn().mockResolvedValue(true),
    onReveal: vi.fn(), onRestored: vi.fn(), ...over,
  };
  return { props, ui: <I18nProvider><HistoryView {...props} /></I18nProvider> };
}

beforeEach(() => {
  vi.clearAllMocks();
  mocks.settingsGet.mockResolvedValue({ language: "ko" });
  mocks.listForNode.mockResolvedValue([
    { id: "same", reason: "manual", created_at: 4000, doc_preview: "", same_as_current: true },
    { id: "agent", reason: "companion-before", created_at: 3000, doc_preview: "" },
    { id: "repeat", reason: "manual", created_at: 2000, doc_preview: "", same_as_older: true },
    { id: "old", reason: "restore-before", created_at: 1000, doc_preview: "" },
  ]);
  mocks.compareCurrent.mockImplementation((id: string) => Promise.resolve({
    node_id: "n1", snapshot_id: id, reason: "manual", created_at: 1, before: BEFORE[id], after: NOW,
  }));
});

describe("HistoryView", () => {
  it("opens on the newest version that differs from the manuscript, marking the changed words", async () => {
    const { ui, props } = view();
    render(ui);

    const change = await screen.findByTestId("history-change");
    expect(screen.getByTestId("history-select")).toHaveValue("agent");
    expect(within(change).getByText("천천히", { selector: "mark" })).toBeInTheDocument();
    expect(within(change).getByText("벌컥", { selector: "mark" })).toBeInTheDocument();
    expect(screen.getByTestId("history-count")).toHaveTextContent("변경 1곳");
    // "Now" must be what is on screen, so what was typed last is saved first.
    expect(props.flush).toHaveBeenCalled();
  });

  it("names why each version was kept and leaves out one that repeats an older", async () => {
    render(view().ui);
    await screen.findByTestId("history-change");
    const labels = within(screen.getByTestId("history-select")).getAllByRole("option").map((o) => o.textContent);
    expect(labels).toHaveLength(3);
    expect(labels[0]).toContain("수동 저장");
    expect(labels[1]).toContain("AI 수정 전");
    expect(labels[2]).toContain("복원 전");
  });

  it("shows the version an agent's reply asked for, and the same one when asked again", async () => {
    const request = { nodeId: "n1", snapshotId: "old", nonce: 1 };
    const { rerender } = render(view({ request }).ui);
    await waitFor(() => expect(screen.getByTestId("history-select")).toHaveValue("old"));

    await userEvent.selectOptions(screen.getByTestId("history-select"), "same");
    expect(await screen.findByText("이 버전은 지금 원고와 본문이 같습니다.")).toBeInTheDocument();

    rerender(view({ request: { ...request, nonce: 2 } }).ui);
    await waitFor(() => expect(screen.getByTestId("history-select")).toHaveValue("old"));
  });

  it("ignores a request left over from another scene", async () => {
    render(view({ request: { nodeId: "n2", snapshotId: "old", nonce: 1 } }).ui);
    await screen.findByTestId("history-change");
    expect(screen.getByTestId("history-select")).toHaveValue("agent");
  });

  it("folds what did not change, and shows it on request", async () => {
    render(view().ui);
    await screen.findByTestId("history-change");
    expect(screen.queryByText("끝 문단")).toBeNull();
    await userEvent.click(screen.getByRole("checkbox", { name: "전체 보기" }));
    expect(screen.getByText("끝 문단")).toBeInTheDocument();
  });

  it("takes the writer to the changed paragraph", async () => {
    const { ui, props } = view();
    render(ui);
    await userEvent.click(await screen.findByRole("button", { name: "원고 2문단으로 이동" }));
    expect(props.onReveal).toHaveBeenCalledWith(2);
  });

  it("saves the last keystrokes before restoring, and only after the writer agrees", async () => {
    const order: string[] = [];
    const restored = { id: "n1" };
    mocks.restore.mockImplementation(() => { order.push("restore"); return Promise.resolve(restored); });
    const confirm = vi.fn().mockResolvedValueOnce(false).mockResolvedValue(true);
    const flush = vi.fn(() => { order.push("flush"); return Promise.resolve(); });
    const { ui, props } = view({ confirm, flush });
    render(ui);
    await screen.findByTestId("history-change");
    order.length = 0;

    const button = screen.getByRole("button", { name: "이 버전으로 복원" });
    await userEvent.click(button);
    expect(order).toEqual([]);
    await userEvent.click(button);
    await waitFor(() => expect(props.onRestored).toHaveBeenCalledWith(restored));
    expect(order).toEqual(["flush", "restore"]);
    expect(mocks.restore).toHaveBeenCalledWith("agent");
  });

  it("says so when a scene has no versions", async () => {
    mocks.listForNode.mockResolvedValue([]);
    render(view().ui);
    expect(await screen.findByText(/아직 저장된 버전이 없습니다/)).toBeInTheDocument();
  });
});

it("passes just the chosen change with the comparison it came from", async () => {
  const onRevert = vi.fn().mockResolvedValue(undefined);
  const { ui, props } = view({onRevert});
  render(ui);
  await userEvent.click(await screen.findByRole("button", {name:"이 변경 되돌리기"}));
  expect(onRevert).toHaveBeenCalledWith(expect.objectContaining({snapshot_id:"agent"}), expect.objectContaining({at:2}));
  expect(props.onRestored).not.toHaveBeenCalled();
  expect(mocks.restore).not.toHaveBeenCalled();
});

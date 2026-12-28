import { act, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { I18nProvider } from "../../lib/i18n";
import type { AgentReviewStatus } from "../../lib/types";

const mocks = vi.hoisted(() => ({
  listeners: new Map<string, (e: { payload: unknown }) => void>(),
  reviewStatus: vi.fn(),
}));
vi.mock("@tauri-apps/api/event", () => ({
  listen: (name: string, cb: (e: { payload: unknown }) => void) => {
    mocks.listeners.set(name, cb);
    return Promise.resolve(() => mocks.listeners.delete(name));
  },
}));
vi.mock("../../lib/rpc", () => ({
  agent: { reviewStatus: mocks.reviewStatus },
  settings: { get: vi.fn().mockResolvedValue({ language: "ko" }) },
}));

import { ReviewStatus } from "./ReviewStatus";

function status(over: Partial<AgentReviewStatus>): AgentReviewStatus {
  return {
    node_id: "n1", label: "씬 1 — 비", state: "done", reason: "", findings: 0, content_version: 1, reviewed_version: 1, ...over,
  };
}

function renderIt(nodeIds = ["n1"]) {
  return render(
    <I18nProvider>
      <ReviewStatus projectId="p1" nodeIds={nodeIds} />
    </I18nProvider>,
  );
}

async function lines(): Promise<string[]> {
  await waitFor(() => expect(screen.queryAllByTestId("agent-review-line").length).toBeGreaterThan(0));
  return screen.getAllByTestId("agent-review-line").map((l) => l.textContent ?? "");
}

describe("ReviewStatus", () => {
  beforeEach(() => {
    mocks.listeners.clear();
    mocks.reviewStatus.mockReset();
  });

  it.each([
    [{ state: "pending" }, "대기 중"],
    [{ state: "done", findings: 3 }, "완료 · 지적 3건"],
    [{ state: "done", findings: 0 }, "지적 없음"],
    [{ state: "failed", reason: "timeout" }, "실패(시간 초과)"],
    [{ state: "failed", reason: "budget" }, "실패(도구 호출 한도 도달)"],
    [{ state: "failed", reason: "no_report" }, "실패(보고 없음)"],
    [{ state: "failed", reason: "partial_read" }, "실패(장면을 일부만 읽음)"],
    [{ state: "stale" }, "재검수 필요"],
    [{ state: "skipped", reason: "cap" }, "제외(장면 수 상한)"],
  ] as const)("says %j as %s", async (over, text) => {
    mocks.reviewStatus.mockResolvedValue([status(over)]);
    renderIt();
    const [line] = await lines();
    expect(line).toContain("독립 검수");
    expect(line).toContain(text);
    expect(mocks.reviewStatus).toHaveBeenCalledWith("p1", ["n1"]);
  });

  it("names a scene not yet reviewed beside one that was, and draws nothing when none was", async () => {
    mocks.reviewStatus.mockResolvedValue([status({}), status({ node_id: "n2", label: "씬 2", state: "not_run" })]);
    const { unmount } = renderIt(["n1", "n2"]);
    expect(await lines()).toEqual([expect.stringContaining("지적 없음"), expect.stringContaining("미실행")]);
    unmount();

    mocks.reviewStatus.mockResolvedValue([status({ state: "not_run" })]);
    renderIt();
    await waitFor(() => expect(mocks.reviewStatus).toHaveBeenCalledTimes(2));
    expect(screen.queryByTestId("agent-review")).toBeNull();
  });

  it("refreshes when the engine says the review moved, and ignores another work's", async () => {
    mocks.reviewStatus.mockResolvedValue([status({ state: "pending" })]);
    renderIt();
    expect((await lines())[0]).toContain("대기 중");

    mocks.reviewStatus.mockResolvedValue([status({ state: "done", findings: 1 })]);
    await act(async () => {
      mocks.listeners.get("agent-review")?.({ payload: { project_id: "other", node_ids: ["n1"] } });
    });
    expect(mocks.reviewStatus).toHaveBeenCalledTimes(1);

    await act(async () => {
      mocks.listeners.get("agent-review")?.({ payload: { project_id: "p1", node_ids: ["n1"] } });
    });
    await waitFor(() => expect(screen.getByTestId("agent-review-line").textContent).toContain("지적 1건"));
  });
});

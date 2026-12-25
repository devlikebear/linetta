import { act, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const rpc = vi.hoisted(() => ({ quota: vi.fn() }));

vi.mock("../../lib/rpc", () => ({ providers: { quota: rpc.quota } }));
vi.mock("../../lib/i18n", () => ({
  useI18n: () => ({
    language: "en",
    t: (key: string, vars?: Record<string, string | number>) =>
      vars ? `${key}:${Object.entries(vars).map(([k, v]) => `${k}=${v}`).join(",")}` : key,
  }),
}));

import { QuotaGauge } from "./QuotaGauge";

const HOUR = 3_600_000;
const answer = (...limits: object[]) => ({ provider: "claude-code", checked_at: Date.now(), limits });

describe("QuotaGauge", () => {
  beforeEach(() => vi.clearAllMocks());
  afterEach(() => vi.useRealTimers());

  it("shows the account's limits, and a model's own only for that model", async () => {
    rpc.quota.mockResolvedValue(
      answer(
        { window_minutes: 10080, model: "Fable", remaining: 0.3 },
        { window_minutes: 10080, remaining: 0.74 },
        { window_minutes: 300, remaining: 0.6 },
      ),
    );
    const { rerender } = render(<QuotaGauge provider="claude-code" model="opus" turns={0} />);
    await screen.findByTestId("agent-quota");
    expect(screen.getAllByRole("meter").map((m) => [m.getAttribute("aria-label"), m.getAttribute("aria-valuenow")])).toEqual([
      ["quota.window.5h", "60"],
      ["quota.window.weekly", "74"],
    ]);
    rerender(<QuotaGauge provider="claude-code" model="claude-fable-5-2" turns={0} />);
    expect(screen.getAllByRole("meter")).toHaveLength(3);
  });

  it("says when a limit resets once it is running low", async () => {
    rpc.quota.mockResolvedValue(
      answer(
        { window_minutes: 300, remaining: 0.08, resets_at: Date.now() + HOUR },
        { window_minutes: 10080, remaining: 0.74, resets_at: Date.now() + 50 * HOUR },
      ),
    );
    render(<QuotaGauge provider="claude-code" turns={0} />);
    await screen.findByTestId("agent-quota");
    const [fiveHours, weekly] = screen.getAllByTestId("agent-quota-item");
    expect(fiveHours).toHaveClass("is-out");
    expect(fiveHours).toHaveTextContent("quota.resets");
    expect(weekly).toHaveClass("is-ok");
    expect(weekly).not.toHaveTextContent("quota.resets");
  });

  it("renders nothing when there is nothing to show or the call fails", async () => {
    rpc.quota.mockResolvedValueOnce(answer());
    const { container, rerender } = render(<QuotaGauge provider="openai-codex" turns={0} />);
    await act(async () => {});
    expect(container).toBeEmptyDOMElement();

    rpc.quota.mockResolvedValueOnce(answer({ window_minutes: 300, remaining: 0.5 }));
    rerender(<QuotaGauge provider="openai-codex" turns={1} />);
    await screen.findByTestId("agent-quota");

    rpc.quota.mockRejectedValueOnce(new Error("engine is gone"));
    rerender(<QuotaGauge provider="openai-codex" turns={2} />);
    await act(async () => {});
    expect(container).toBeEmptyDOMElement();
  });

  it("asks for a newer answer after a turn, and for any answer on focus", async () => {
    rpc.quota.mockResolvedValue(answer({ window_minutes: 300, remaining: 0.5 }));
    const { rerender } = render(<QuotaGauge provider="claude-code" turns={3} />);
    await act(async () => {});
    rerender(<QuotaGauge provider="claude-code" turns={4} />);
    await act(async () => {});
    await act(async () => {
      window.dispatchEvent(new Event("focus"));
    });
    expect(rpc.quota.mock.calls).toEqual([
      ["claude-code", false],
      ["claude-code", true],
      ["claude-code", false],
    ]);
  });

  it("asks again when a limit resets", async () => {
    vi.useFakeTimers();
    rpc.quota.mockResolvedValueOnce(answer({ window_minutes: 300, remaining: 0.1, resets_at: Date.now() + HOUR }));
    render(<QuotaGauge provider="claude-code" turns={0} />);
    await act(async () => {});
    rpc.quota.mockResolvedValue(answer({ window_minutes: 300, remaining: 1 }));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(HOUR + 2000);
    });
    expect(rpc.quota).toHaveBeenCalledTimes(2);
    expect(screen.getByRole("meter")).toHaveAttribute("aria-valuenow", "100");
  });
});

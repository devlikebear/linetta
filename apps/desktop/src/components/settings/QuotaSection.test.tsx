import { act, fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const rpc = vi.hoisted(() => ({ list: vi.fn(), quota: vi.fn() }));

vi.mock("../../lib/rpc", () => ({ providers: { list: rpc.list, quota: rpc.quota } }));
vi.mock("../../lib/i18n", () => ({
  useI18n: () => ({
    language: "en",
    t: (key: string, vars?: Record<string, string | number>) =>
      vars ? `${key}:${Object.entries(vars).map(([k, v]) => `${k}=${v}`).join(",")}` : key,
  }),
}));

import { QuotaSection } from "./QuotaSection";

const row = (id: string, ready = true) => ({ id, auth: "cli", active: false, configured: ready, consented: ready });
const none = (provider: string) => ({ provider, checked_at: 0, limits: [] });

describe("QuotaSection", () => {
  beforeEach(() => vi.clearAllMocks());

  it("shows each limit with its reset and what Linetta spent in it", async () => {
    rpc.list.mockResolvedValue([row("claude-code"), row("anthropic"), row("antigravity", false)]);
    rpc.quota.mockResolvedValue({
      provider: "claude-code",
      checked_at: Date.now(),
      limits: [
        { window_minutes: 10080, model: "Fable", remaining: 0.2, resets_at: Date.now() + 1000 },
        { window_minutes: 300, remaining: 0.6, resets_at: Date.now() + 1000, spent: 12_800 },
      ],
    });
    render(<QuotaSection />);
    const limits = await screen.findAllByTestId("quota-limit");
    expect(limits).toHaveLength(2);
    expect(limits[0]).toHaveTextContent("quota.window.5h");
    expect(limits[0]).toHaveTextContent("quota.remaining:percent=60");
    expect(limits[0]).toHaveTextContent("settings.quota.spent:tokens=12.8K");
    expect(limits[1]).toHaveClass("is-low");
    expect(limits[1]).not.toHaveTextContent("settings.quota.spent");
    // Neither the API key provider nor the one that is not set up is asked.
    expect(rpc.quota.mock.calls).toEqual([["claude-code", false]]);
  });

  it("leaves out a provider that cannot be read, and itself when none can", async () => {
    rpc.list.mockResolvedValue([row("claude-code"), row("antigravity")]);
    rpc.quota.mockImplementation((id: string) =>
      id === "claude-code" ? Promise.reject(new Error("gone")) : Promise.resolve(none(id)),
    );
    const { container } = render(<QuotaSection />);
    await act(async () => {});
    expect(rpc.quota).toHaveBeenCalledTimes(2);
    expect(container).toBeEmptyDOMElement();
  });

  it("says why Codex has no numbers before its first reply", async () => {
    rpc.list.mockResolvedValue([row("openai-codex")]);
    rpc.quota.mockResolvedValue(none("openai-codex"));
    render(<QuotaSection />);
    expect(await screen.findByText("settings.quota.afterReply")).toBeInTheDocument();
  });

  it("checks again on request", async () => {
    rpc.list.mockResolvedValue([row("openai-codex")]);
    rpc.quota.mockResolvedValue(none("openai-codex"));
    render(<QuotaSection />);
    await screen.findByText("settings.quota.afterReply");
    await act(async () => {
      fireEvent.click(screen.getByTestId("quota-refresh"));
    });
    expect(rpc.quota).toHaveBeenLastCalledWith("openai-codex", true);
  });
});

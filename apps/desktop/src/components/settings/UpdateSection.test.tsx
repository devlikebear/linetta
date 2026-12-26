import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

const rpc = vi.hoisted(() => ({
  updateStatus: vi.fn(),
  updateCheck: vi.fn(),
  updateDownload: vi.fn(),
  updateSetAuto: vi.fn(),
}));
const restart = vi.hoisted(() => vi.fn());

vi.mock("../../lib/rpc", () => rpc);
vi.mock("../../lib/i18n", () => ({ useI18n: () => ({ t: (key: string) => key }) }));
vi.mock("../../hooks/useEngineEvent", () => ({ useEngineEvent: () => {} }));
vi.mock("../../hooks/useUpdateRestart", () => ({
  useUpdateRestart: () => ({ restart, restarting: false }),
}));

import { UpdateSection } from "./UpdateSection";

const base = {
  phase: "idle",
  current: "1.35.0",
  version: null,
  downloaded: 0,
  total: null,
  error: null,
  explicit: false,
  dismissed: false,
  auto: true,
  applies_on_quit: true,
};

async function show(status: object) {
  rpc.updateStatus.mockResolvedValue({ ...base, ...status });
  render(<UpdateSection />);
  await act(async () => {});
}

describe("UpdateSection", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    rpc.updateSetAuto.mockImplementation(async (auto: boolean) => ({ ...base, auto }));
    rpc.updateCheck.mockResolvedValue(undefined);
  });

  it("turns automatic updates off and checks on demand", async () => {
    await show({});
    await userEvent.click(screen.getByText("update.check"));
    expect(rpc.updateCheck).toHaveBeenCalled();
    await userEvent.click(screen.getByTestId("update-auto"));
    expect(rpc.updateSetAuto).toHaveBeenCalledWith(false);
    await waitFor(() =>
      expect(screen.getByTestId("update-auto")).toHaveAttribute("aria-checked", "false"),
    );
  });

  it("offers the restart even after the notice was closed", async () => {
    await show({ phase: "ready", version: "1.36.0", dismissed: true });
    await userEvent.click(screen.getByText("update.restart"));
    expect(restart).toHaveBeenCalled();
  });

  it("stays hidden where a store does the updating", async () => {
    rpc.updateStatus.mockRejectedValue(new Error("unknown command"));
    render(<UpdateSection />);
    await act(async () => {});
    expect(screen.queryByTestId("update-section")).not.toBeInTheDocument();
  });
});

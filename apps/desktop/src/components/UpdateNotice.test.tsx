import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, useLocation } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { UpdateStatus } from "../lib/rpc";

const rpc = vi.hoisted(() => ({
  updateStatus: vi.fn(),
  updateDismiss: vi.fn(),
  updateDownload: vi.fn(),
  updateOpenReleasePage: vi.fn(),
  updateRestart: vi.fn(),
}));
const events = vi.hoisted(() => new Map<string, (payload: unknown) => void>());

vi.mock("../lib/rpc", () => rpc);
vi.mock("../lib/i18n", () => {
  const t = (key: string, vars?: Record<string, unknown>) =>
    vars ? `${key} ${Object.values(vars).join(" ")}` : key;
  return { useI18n: () => ({ language: "ko", t }) };
});
vi.mock("../hooks/useEngineEvent", () => ({
  useEngineEvent: (name: string, handler: (payload: unknown) => void) => {
    events.set(name, handler);
  },
}));

import { onBeforeRestart } from "../lib/beforeRestart";
import { keepUpdateResume, takeUpdateResume } from "../lib/updateResume";
import { ToastProvider } from "./ToastProvider";
import { UpdateNotice } from "./UpdateNotice";

const base: UpdateStatus = {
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

function Where() {
  return <output data-testid="where">{useLocation().pathname}</output>;
}

async function show(status: Partial<UpdateStatus>, at = "/workspace/p1") {
  rpc.updateStatus.mockResolvedValue({ ...base, ...status });
  render(
    <MemoryRouter initialEntries={[at]}>
      <ToastProvider>
        <UpdateNotice />
        <Where />
      </ToastProvider>
    </MemoryRouter>,
  );
  await act(async () => {});
}

const ready = { phase: "ready", version: "1.36.0" } as const;

describe("UpdateNotice", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    rpc.updateRestart.mockResolvedValue(undefined);
    rpc.updateDismiss.mockResolvedValue({ ...base, ...ready, dismissed: true });
  });

  it("shows how far the download is and follows the shell", async () => {
    await show({ phase: "downloading", version: "1.36.0", downloaded: 30, total: 200 });
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "15");
    act(() => events.get("update-status")!({ ...base, ...ready }));
    expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
    expect(screen.getByText("update.ready 1.36.0")).toBeInTheDocument();
  });

  it("stays silent about a scheduled check, and answers one the writer asked for", async () => {
    await show({ phase: "failed", error: "offline" });
    expect(screen.queryByTestId("update-notice")).not.toBeInTheDocument();
    act(() => events.get("update-status")!({ ...base, phase: "failed", error: "offline", explicit: true }));
    expect(screen.getByText("offline")).toBeInTheDocument();
  });

  it("saves the open scene before restarting, and remembers the screen", async () => {
    const order: string[] = [];
    const off = onBeforeRestart(async () => {
      order.push("save");
      return true;
    });
    rpc.updateRestart.mockImplementation(async () => {
      order.push("restart");
    });
    await show(ready);
    await userEvent.click(screen.getByText("update.restart"));
    await waitFor(() => expect(order).toEqual(["save", "restart"]));
    expect(takeUpdateResume()).toEqual({ path: "/workspace/p1", from: "1.35.0" });
    off();
  });

  it("does not restart when the text could not be saved", async () => {
    const off = onBeforeRestart(async () => false);
    await show(ready);
    await userEvent.click(screen.getByText("update.restart"));
    expect(await screen.findByText("update.saveFailed")).toBeInTheDocument();
    expect(rpc.updateRestart).not.toHaveBeenCalled();
    off();
  });

  it("warns once while the agent is working", async () => {
    await show(ready);
    act(() => events.get("agent-delta")!({ project_id: "p2" }));
    await userEvent.click(screen.getByText("update.restart"));
    expect(screen.getByText("update.agentRunning")).toBeInTheDocument();
    expect(rpc.updateRestart).not.toHaveBeenCalled();
    await userEvent.click(screen.getByText("update.restartAnyway"));
    await waitFor(() => expect(rpc.updateRestart).toHaveBeenCalled());
  });

  it("goes away when closed", async () => {
    await show(ready);
    await userEvent.click(screen.getByLabelText("update.close"));
    await waitFor(() => expect(screen.queryByTestId("update-notice")).not.toBeInTheDocument());
  });

  it("opens the new version where the writer left, once", async () => {
    keepUpdateResume({ path: "/workspace/p9", from: "1.34.0" });
    await show({}, "/");
    expect(screen.getByTestId("where")).toHaveTextContent("/workspace/p9");
    expect(screen.getByText("update.done 1.35.0")).toBeInTheDocument();
    expect(takeUpdateResume()).toBeNull();
  });

  it("draws nothing where a store does the updating", async () => {
    rpc.updateStatus.mockRejectedValue(new Error("unknown command"));
    render(
      <MemoryRouter>
        <ToastProvider>
          <UpdateNotice />
        </ToastProvider>
      </MemoryRouter>,
    );
    await act(async () => {});
    expect(screen.queryByTestId("update-notice")).not.toBeInTheDocument();
  });
});

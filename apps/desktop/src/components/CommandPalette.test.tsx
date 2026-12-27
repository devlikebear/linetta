import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { I18nProvider } from "../lib/i18n";
import { CommandPalette, type Command } from "./CommandPalette";

const mocks = vi.hoisted(() => ({
  settingsGet: vi.fn(),
}));

vi.mock("../lib/rpc", () => ({
  settings: {
    get: mocks.settingsGet,
  },
}));

beforeEach(() => {
  vi.clearAllMocks();
  mocks.settingsGet.mockResolvedValue({ language: "ko" });
});

function renderPalette(commands: Command[], onClose = vi.fn()) {
  render(
    <I18nProvider>
      <CommandPalette open onClose={onClose} commands={commands} />
    </I18nProvider>,
  );
  return { onClose };
}

describe("CommandPalette", () => {
  it("filters commands and runs the selected command", async () => {
    const user = userEvent.setup();
    const run = vi.fn();
    const other = vi.fn();
    const { onClose } = renderPalette([
      { id: "new", section: "노드", label: "새 씬", run },
      { id: "settings", section: "프로젝트", label: "설정 열기", run: other },
    ]);

    await user.type(screen.getByPlaceholderText("명령 검색…"), "설정");
    await user.keyboard("{Enter}");

    expect(run).not.toHaveBeenCalled();
    expect(other).toHaveBeenCalledOnce();
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("lists what it found under the commands, each heading once, in the order the arrows follow", async () => {
    const user = userEvent.setup();
    const passage = vi.fn();
    const find = vi.fn().mockResolvedValue([
      { id: "hit", section: "원고 속 문장", label: "해인은 소금기를 긁어냈다.", icon: "text", run: passage },
    ]);
    render(
      <I18nProvider>
        <CommandPalette
          open
          onClose={vi.fn()}
          commands={[
            { id: "a", section: "이동", label: "소금 기둥", run: vi.fn() },
            { id: "b", section: "보기", label: "소금 보기", run: vi.fn() },
            { id: "c", section: "이동", label: "소금 등대", run: vi.fn() },
          ]}
          find={find}
        />
      </I18nProvider>,
    );

    await user.type(screen.getByRole("textbox"), "소금");
    expect(await screen.findByText("원고 속 문장")).toBeInTheDocument();
    expect(screen.getAllByText("이동", { selector: ".palette-section" })).toHaveLength(1);

    await user.keyboard("{ArrowDown}{ArrowDown}{ArrowDown}{Enter}");
    expect(passage).toHaveBeenCalledOnce();
  });

  it("does not run disabled commands", async () => {
    const user = userEvent.setup();
    const run = vi.fn();
    renderPalette([{ id: "missing", section: "이동", label: "이전 씬", disabled: true, run }]);

    await user.keyboard("{Enter}");

    expect(run).not.toHaveBeenCalled();
  });

  it("finds commands by hint and keywords", async () => {
    const user = userEvent.setup();
    const runHistory = vi.fn();
    const runSettings = vi.fn();
    renderPalette([
      {
        id: "history",
        section: "프로젝트",
        label: "편집 히스토리 / 버전 비교",
        hint: "버전 · 복원 · diff",
        keywords: ["rollback"],
        run: runHistory,
      },
      { id: "settings", section: "프로젝트", label: "설정 열기", run: runSettings },
    ]);

    await user.type(screen.getByPlaceholderText("명령 검색…"), "복원");
    expect(screen.getByText("편집 히스토리 / 버전 비교")).toBeInTheDocument();
    expect(screen.queryByText("설정 열기")).not.toBeInTheDocument();

    await user.clear(screen.getByPlaceholderText("명령 검색…"));
    await user.type(screen.getByPlaceholderText("명령 검색…"), "rollback");
    await user.keyboard("{Enter}");

    expect(runHistory).toHaveBeenCalledOnce();
    expect(runSettings).not.toHaveBeenCalled();
  });
});

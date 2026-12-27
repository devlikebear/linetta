import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { I18nProvider } from "../lib/i18n";
import type { Settings } from "../lib/types";
import { ViewPopover } from "./ViewPopover";

vi.mock("../lib/rpc", () => ({ settings: { get: vi.fn().mockResolvedValue({ language: "ko" }) } }));

async function open(settings: Partial<Settings>) {
  const onApply = vi.fn();
  const user = userEvent.setup();
  render(
    <I18nProvider>
      <ViewPopover
        settings={settings as Settings}
        onApply={onApply}
        typewriter={false}
        onToggleTypewriter={vi.fn()}
        focus={false}
        onToggleFocus={vi.fn()}
      />
    </I18nProvider>,
  );
  await user.click(screen.getByTestId("ws-tool-view"));
  return { onApply, user };
}

describe("ViewPopover", () => {
  it("steps within the sizes the settings allow", async () => {
    const { onApply, user } = await open({ editor_font_size: 22, editor_line_height: 1.92 });
    const [, larger, , looser] = screen.getAllByRole("button", { name: /글자 크기|줄간격/ });

    await user.click(larger);
    expect(onApply).toHaveBeenLastCalledWith({ editor_font_size: 22 });
    await user.click(looser);
    expect(onApply).toHaveBeenLastCalledWith({ editor_line_height: 2 });
  });

  it("changes the paper and the theme on their own, and closes on Escape", async () => {
    const { onApply, user } = await open({ palette: "hanji", theme: "light" });

    await user.click(screen.getByRole("radio", { name: "회색" }));
    expect(onApply).toHaveBeenLastCalledWith({ palette: "press" });
    await user.click(screen.getByRole("button", { name: "다크" }));
    expect(onApply).toHaveBeenLastCalledWith({ theme: "dark" });

    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });
});

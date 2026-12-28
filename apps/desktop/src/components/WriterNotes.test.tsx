import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { I18nProvider } from "../lib/i18n";
import { ReasonNote, WriterNotes } from "./WriterNotes";
import { TimeTable } from "./TimeTable";
import { writerNotes } from "../lib/rpc";

vi.mock("../lib/rpc", () => ({
  syncApi: { touch: async () => {} },
  settings: { get: async () => ({ language: "ko" }) },
  ledger: { storyTime: async () => ({
    clocks: { s: 8 }, scenes: [{ node_id: "s", label: "1화" }], events: [], ages: [],
  }) },
  writerNotes: { list: async () => ({ "version:x": "복선", weekday: "1" }), set: vi.fn() },
}));

it("edits a version reason separately from the story weekday and shows dates without events", async () => {
  const user = userEvent.setup();
  render(<I18nProvider><WriterNotes projectId="p">
    <ReasonNote noteKey="version:x" /><TimeTable projectId="p" />
  </WriterNotes></I18nProvider>);
  await user.type(await screen.findByDisplayValue("복선"), " 회수{Enter}");
  await waitFor(() => expect(writerNotes.set).toHaveBeenCalledWith("p", "version:x", "복선 회수"));
  await user.click(screen.getByText("작중 시간"));
  await screen.findByText("8일 · 월");
  await user.selectOptions(screen.getByRole("combobox", { name: /요일/ }), "2");
  await screen.findByText("8일 · 화");
  expect(writerNotes.set).toHaveBeenCalledWith("p", "weekday", "2");
});

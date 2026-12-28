import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { I18nProvider } from "../lib/i18n";
import { StyleSection } from "./StyleSection";

const mocks = vi.hoisted(() => ({
  listeners: new Map<string, (e: { payload: unknown }) => void>(),
  getProject: vi.fn(),
  updateProject: vi.fn(),
  getRules: vi.fn(),
  setRules: vi.fn(),
  check: vi.fn(),
  compare: vi.fn(),
  listTree: vi.fn(),
  getDraft: vi.fn(),
  approveDraft: vi.fn(),
  discardDraft: vi.fn(),
  listCorrections: vi.fn(),
  addCorrection: vi.fn(),
  decideCorrection: vi.fn(),
  deleteCorrection: vi.fn(),
}));
vi.mock("@tauri-apps/api/event", () => ({ listen: (name: string, cb: (e: { payload: unknown }) => void) => {
  mocks.listeners.set(name, cb); return Promise.resolve(() => mocks.listeners.delete(name));
} }));
vi.mock("../lib/rpc", () => ({
  nodes: { listTree: mocks.listTree },
  ledger: { list: vi.fn().mockResolvedValue({ entries: [], parts: [], labels: {} }) },
  settings: { get: vi.fn().mockResolvedValue({ language: "en" }) },
  projects: { get: mocks.getProject, update: mocks.updateProject },
  style: {
    getRules: mocks.getRules, setRules: mocks.setRules, check: mocks.check, compare: mocks.compare,
    getDraft: mocks.getDraft, approveDraft: mocks.approveDraft, discardDraft: mocks.discardDraft,
    listCorrections: mocks.listCorrections, addCorrection: mocks.addCorrection,
    decideCorrection: mocks.decideCorrection, deleteCorrection: mocks.deleteCorrection,
  },
}));

const rules = { project_id: "p", avoid_phrases: ["it was as if", "very"], max_sentence_chars: 120, updated_at: 1 };
const rhythm = (n: number, median: number | null, per1000: number, runs = 0) =>
  ({ dialogue_paragraphs: n, dialogue_median: median, body_chars: 1000, dialogue_per_1000: per1000, long_runs: runs });
const noAnchorResult = {
  anchor: null,
  comparison: { status: "unavailable", reason: "no_anchor", median_ratio: null, density_ratio: null, anchor: rhythm(0, null, 0), target: rhythm(0, null, 0) },
};
const anchorInfo = { node_id: "a1", label: "Ep 1", title: "", content_version: 7, set_version: 7, changed: false };
const leaves = [
  { id: "a1", kind: "leaf", label: "Ep 1", word_count: 900, content_version: 7 },
  { id: "n1", kind: "leaf", label: "Ep 9", word_count: 900, content_version: 3 },
];
const noDraft = { pending: false, draft: { project_id: "p", body: "", author: "", created_at: 0 }, limit: 2200 };
const pendingDraft = {
  pending: true, limit: 2200,
  draft: { project_id: "p", body: "Short sentences. Past tense.", author: "agent", created_at: 5 },
};

function renderSection(props: Partial<Parameters<typeof StyleSection>[0]> = {}) {
  return render(<I18nProvider><StyleSection projectId="p" nodeId="n1" {...props} /></I18nProvider>);
}

describe("StyleSection", () => {
  beforeEach(() => {
    mocks.listeners.clear();
    mocks.getProject.mockReset().mockResolvedValue({ id: "p", style_notes: "Dry and plain." });
    mocks.updateProject.mockReset();
    mocks.getRules.mockReset().mockResolvedValue(rules);
    mocks.setRules.mockReset();
    mocks.check.mockReset();
    mocks.listTree.mockReset().mockResolvedValue([]);
    mocks.compare.mockReset().mockResolvedValue(noAnchorResult);
    mocks.getDraft.mockReset().mockResolvedValue(noDraft);
    mocks.approveDraft.mockReset();
    mocks.discardDraft.mockReset();
    mocks.listCorrections.mockReset().mockResolvedValue([]);
    mocks.addCorrection.mockReset();
    mocks.decideCorrection.mockReset();
    mocks.deleteCorrection.mockReset();
  });

  it("shows the saved rules, one phrase per line", async () => {
    renderSection();
    const box = await screen.findByLabelText(/Phrases to avoid/);
    expect(box).toHaveValue("it was as if\nvery");
    expect(screen.getByLabelText(/Sentence length limit/)).toHaveValue(120);
  });

  it("saves what the writer typed as a phrase list and a number", async () => {
    mocks.setRules.mockResolvedValue({ ...rules, avoid_phrases: ["suddenly"], max_sentence_chars: 0 });
    renderSection();
    const box = await screen.findByLabelText(/Phrases to avoid/);
    fireEvent.change(box, { target: { value: "  suddenly  \n\n" } });
    fireEvent.change(screen.getByLabelText(/Sentence length limit/), { target: { value: "" } });
    fireEvent.click(screen.getByRole("button", { name: "Save rules" }));

    await waitFor(() => expect(mocks.setRules).toHaveBeenCalledWith({
      project_id: "p", avoid_phrases: ["suddenly"], max_sentence_chars: 0, anchor_node_id: "",
      own_sentence_limit: false, ignore_writer_style: false,
    }));
    await waitFor(() => expect(box).toHaveValue("suddenly"));
  });

  it("checks the open scene after flushing the editor, and opens a scene from a result", async () => {
    const order: string[] = [];
    const onBeforeCheck = vi.fn(async () => { order.push("flush"); });
    const onOpenNode = vi.fn();
    mocks.check.mockImplementation(async () => {
      order.push("check");
      return {
        rules, scenes_checked: 1, total: 2, truncated: false,
        violations: [
          { node_id: "n1", label: "Scene 1", rule: "avoid_phrase", paragraph: 2, phrase: "very", excerpt: "…it was very quiet…" },
          { node_id: "n1", label: "Scene 1", rule: "sentence_too_long", paragraph: 3, excerpt: "A long one…", length: 140, limit: 120 },
        ],
      };
    });
    renderSection({ onBeforeCheck, onOpenNode });
    await screen.findByLabelText(/Phrases to avoid/);
    fireEvent.click(screen.getByRole("button", { name: "Check this scene" }));

    expect(await screen.findByText("2 place(s) break a rule across 1 scene(s).")).toBeInTheDocument();
    expect(order).toEqual(["flush", "check"]);
    expect(mocks.check).toHaveBeenCalledWith("p", "n1");
    expect(screen.getByText("Phrase to avoid: very")).toBeInTheDocument();
    expect(screen.getByText("…it was very quiet…")).toBeInTheDocument();
    expect(screen.getByText("Long sentence: 140 characters (limit 120)")).toBeInTheDocument();

    fireEvent.click(screen.getAllByRole("button", { name: "Scene 1 · paragraph 2" })[0]);
    expect(onOpenNode).toHaveBeenCalledWith("n1");
  });

  it("checks the whole work without a scene id", async () => {
    mocks.check.mockResolvedValue({ rules, scenes_checked: 12, total: 0, truncated: false, violations: [] });
    renderSection();
    await screen.findByLabelText(/Phrases to avoid/);
    fireEvent.click(screen.getByRole("button", { name: "Check the whole work" }));

    expect(await screen.findByText("No rule is broken in 12 scene(s).")).toBeInTheDocument();
    expect(mocks.check).toHaveBeenCalledWith("p", undefined);
  });

  // "No violations" and "nothing was checked" are different results, and the
  // second must never be shown as the first.
  it("says nothing was checked when no rules are saved", async () => {
    const empty = { project_id: "p", avoid_phrases: [], max_sentence_chars: 0, updated_at: 0 };
    mocks.getRules.mockResolvedValue(empty);
    mocks.check.mockResolvedValue({ rules: empty, scenes_checked: 3, total: 0, truncated: false, violations: [] });
    renderSection();
    await screen.findByLabelText(/Phrases to avoid/);
    fireEvent.click(screen.getByRole("button", { name: "Check the whole work" }));

    expect(await screen.findByText(/nothing was checked/)).toBeInTheDocument();
    expect(screen.queryByText(/No rule is broken/)).not.toBeInTheDocument();
  });

  it("translates the engine's refusal and drops a report made under the old rules", async () => {
    mocks.check.mockResolvedValue({ rules, scenes_checked: 1, total: 0, truncated: false, violations: [] });
    renderSection();
    await screen.findByLabelText(/Phrases to avoid/);
    fireEvent.click(screen.getByRole("button", { name: "Check the whole work" }));
    await screen.findByText("No rule is broken in 1 scene(s).");

    mocks.setRules.mockRejectedValueOnce({ code: -32602, message: "a phrase to avoid is at most 80 characters", data: { reason: "style_phrase_too_long" } });
    fireEvent.click(screen.getByRole("button", { name: "Save rules" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("A phrase to avoid must be 80 characters or fewer.");

    mocks.setRules.mockResolvedValueOnce(rules);
    fireEvent.click(screen.getByRole("button", { name: "Save rules" }));
    await waitFor(() => expect(screen.queryByText("No rule is broken in 1 scene(s).")).not.toBeInTheDocument());
  });
  it("lets the writer edit and save the style notes", async () => {
    mocks.updateProject.mockResolvedValue({ id: "p", style_notes: "Dry, plain, short." });
    renderSection();
    const box = await screen.findByLabelText(/Style notes/);
    expect(box).toHaveValue("Dry and plain.");
    fireEvent.change(box, { target: { value: "Dry, plain, short." } });
    fireEvent.click(screen.getByRole("button", { name: "Save notes" }));
    await waitFor(() => expect(mocks.updateProject).toHaveBeenCalledWith({ id: "p", style_notes: "Dry, plain, short." }));
  });

  it("reports what is typed but not saved, until it is saved or typed back", async () => {
    const onDirtyChange = vi.fn();
    renderSection({ onDirtyChange });
    const phrases = await screen.findByDisplayValue(/it was as if/);
    const saved = (phrases as HTMLTextAreaElement).value;
    expect(onDirtyChange).not.toHaveBeenCalledWith(true);
    fireEvent.change(phrases, { target: { value: `${saved}\nsuddenly` } });
    expect(onDirtyChange).toHaveBeenLastCalledWith(true);
    fireEvent.change(phrases, { target: { value: saved } });
    expect(onDirtyChange).toHaveBeenLastCalledWith(false);
  });

  it("shows no draft block when nothing is waiting", async () => {
    renderSection();
    await screen.findByLabelText(/Style notes/);
    expect(screen.queryByText("Style profile proposed by an agent")).not.toBeInTheDocument();
    expect(screen.queryByText("Draft waiting")).not.toBeInTheDocument();
  });

  // The draft is the agent's reading, not the writer's wish: it is shown apart
  // from the notes, and only the writer's click moves it.
  it("shows a proposed profile apart from the notes and approves the writer's edit of it", async () => {
    mocks.getDraft.mockResolvedValue(pendingDraft);
    mocks.approveDraft.mockResolvedValue({ style_notes: "Dry and plain.\n\nShort sentences." });
    renderSection();

    const draftBox = await screen.findByLabelText("Style profile draft");
    expect(draftBox).toHaveValue("Short sentences. Past tense.");
    expect(screen.getByText("28 / 2200 characters")).toBeInTheDocument();
    // Not yet in the notes.
    expect(screen.getByLabelText(/Style notes/)).toHaveValue("Dry and plain.");
    expect(mocks.approveDraft).not.toHaveBeenCalled();

    fireEvent.change(draftBox, { target: { value: "Short sentences." } });
    fireEvent.click(screen.getByRole("button", { name: "Add after my style notes" }));

    await waitFor(() => expect(mocks.approveDraft).toHaveBeenCalledWith("p", "Short sentences.", "append"));
    await waitFor(() => expect(screen.getByLabelText(/Style notes/)).toHaveValue("Dry and plain.\n\nShort sentences."));
    expect(screen.queryByLabelText("Style profile draft")).not.toBeInTheDocument();
  });

  it("can replace the notes with the draft, or discard it", async () => {
    mocks.getDraft.mockResolvedValue(pendingDraft);
    mocks.approveDraft.mockResolvedValue({ style_notes: "Short sentences. Past tense." });
    const first = renderSection();
    await screen.findByLabelText("Style profile draft");
    fireEvent.click(screen.getByRole("button", { name: "Replace my style notes with this" }));
    await waitFor(() => expect(mocks.approveDraft).toHaveBeenCalledWith("p", "Short sentences. Past tense.", "replace"));
    first.unmount();

    mocks.discardDraft.mockResolvedValue({ ok: true });
    renderSection();
    await screen.findByLabelText("Style profile draft");
    fireEvent.click(screen.getByRole("button", { name: "Discard" }));
    await waitFor(() => expect(mocks.discardDraft).toHaveBeenCalledWith("p"));
    await waitFor(() => expect(screen.queryByLabelText("Style profile draft")).not.toBeInTheDocument());
    expect(screen.getByLabelText(/Style notes/)).toHaveValue("Dry and plain.");
  });

  it("picks up a draft an agent proposes while the panel is open, for this work only", async () => {
    renderSection();
    await screen.findByLabelText(/Style notes/);
    expect(mocks.getDraft).toHaveBeenCalledTimes(1);

    act(() => mocks.listeners.get("mcp-changed")?.({ payload: { project_id: "other", tool: "linetta_propose_style_profile" } }));
    act(() => mocks.listeners.get("mcp-changed")?.({ payload: { project_id: "p", tool: "linetta_write_scene" } }));
    expect(mocks.getDraft).toHaveBeenCalledTimes(1);

    mocks.getDraft.mockResolvedValue(pendingDraft);
    act(() => mocks.listeners.get("mcp-changed")?.({ payload: { project_id: "p", tool: "linetta_propose_style_profile" } }));
    expect(await screen.findByLabelText("Style profile draft")).toHaveValue("Short sentences. Past tense.");
  });

  it("explains a refused approval and keeps the draft on screen", async () => {
    mocks.getDraft.mockResolvedValue(pendingDraft);
    mocks.approveDraft.mockRejectedValue({ code: -32602, message: "style notes would be over 2200 characters", data: { reason: "style_notes_too_long" } });
    renderSection();
    await screen.findByLabelText("Style profile draft");
    fireEvent.click(screen.getByRole("button", { name: "Add after my style notes" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("over 2200 characters");
    expect(screen.getByLabelText("Style profile draft")).toHaveValue("Short sentences. Past tense.");
  });

  // #181: the writer's default style, inherited and shown but changed only in Settings.
  describe("the writer's default style", () => {
    const writer = { avoid_phrases: ["it was the case"], max_sentence_chars: 80, updated_at: 1 };

    it("looks as before when the writer has no default rules", async () => {
      mocks.getRules.mockResolvedValue({ ...rules, writer: { avoid_phrases: [], max_sentence_chars: 0, updated_at: 0 } });
      renderSection();
      await screen.findByLabelText(/Phrases to avoid/);
      expect(screen.queryByTestId("style-writer-rules")).toBeNull();
      expect(screen.queryByTestId("style-own-limit")).toBeNull();
    });

    it("shows what the work inherits, links to Settings, and can opt out", async () => {
      const onOpenWriterStyle = vi.fn();
      mocks.getRules.mockResolvedValue({ ...rules, max_sentence_chars: 0, own_sentence_limit: false, writer });
      mocks.setRules.mockImplementation(async (r) => ({ ...rules, ...r }));
      renderSection({ onOpenWriterStyle });
      const box = await screen.findByTestId("style-writer-rules");
      expect(box).toHaveTextContent("Phrases to avoid: it was the case");
      expect(box).toHaveTextContent("Sentence limit: 80 characters");
      // Following the writer's limit: there is no box for one of the work's own.
      expect(screen.queryByLabelText(/Sentence length limit/)).toBeNull();

      fireEvent.click(screen.getByRole("button", { name: "Change in Settings" }));
      expect(onOpenWriterStyle).toHaveBeenCalled();

      fireEvent.click(screen.getByTestId("style-follow-writer"));
      await waitFor(() => expect(mocks.setRules).toHaveBeenCalledWith(expect.objectContaining({ ignore_writer_style: true })));
    });

    it("tells the work's own limit, including none, from the writer's", async () => {
      mocks.getRules.mockResolvedValue({ ...rules, max_sentence_chars: 0, own_sentence_limit: false, writer });
      mocks.setRules.mockImplementation(async (r) => ({ ...rules, ...r }));
      renderSection();
      fireEvent.click(await screen.findByTestId("style-own-limit"));
      fireEvent.change(screen.getByLabelText(/Sentence length limit/), { target: { value: "" } });
      fireEvent.click(screen.getByRole("button", { name: "Save rules" }));
      await waitFor(() => expect(mocks.setRules).toHaveBeenCalledWith(expect.objectContaining({
        max_sentence_chars: 0, own_sentence_limit: true, ignore_writer_style: false,
      })));
    });

    // #182: notes alone are something this work inherits too.
    it("shows the writer's style notes the work's brief will carry", async () => {
      mocks.getRules.mockResolvedValue({
        ...rules, writer: { avoid_phrases: [], max_sentence_chars: 0, updated_at: 0 }, writer_notes: "Present tense.",
      });
      renderSection();
      expect(await screen.findByTestId("style-writer-rules")).toHaveTextContent("Style notes: Present tense.");
    });

    it("marks whose rule each violation broke", async () => {
      mocks.getRules.mockResolvedValue({ ...rules, writer });
      mocks.check.mockResolvedValue({
        rules: { ...rules, writer_phrases: ["it was the case"] }, scenes_checked: 1, total: 2, truncated: false,
        violations: [
          { node_id: "n1", label: "Scene 1", rule: "avoid_phrase", paragraph: 1, phrase: "it was the case", excerpt: "it was the case", source: "writer" },
          { node_id: "n1", label: "Scene 1", rule: "avoid_phrase", paragraph: 2, phrase: "very", excerpt: "very", source: "work" },
        ],
      });
      renderSection();
      fireEvent.click(await screen.findByRole("button", { name: "Check the whole work" }));
      const tags = await screen.findAllByTestId("style-violation-source");
      expect(tags.map((tag) => tag.textContent)).toEqual(["Writer's default", "This work"]);
    });
  });

  describe("style anchor", () => {
    it("shows the anchor scene and the version it was set at", async () => {
      mocks.listTree.mockResolvedValue(leaves);
      mocks.getRules.mockResolvedValue({ ...rules, anchor_node_id: "a1", anchor_version: 7 });
      mocks.compare.mockResolvedValue({
        anchor: anchorInfo,
        comparison: { status: "ok", median_ratio: 0.9, density_ratio: 1.1, anchor: rhythm(42, 32, 4.5, 2), target: rhythm(50, 29, 5, 1) },
      });
      renderSection();
      expect(await screen.findByTestId("style-anchor-current")).toHaveTextContent("Anchor scene: Ep 1 · v7");
      expect(screen.queryByText(/edited after it was set/)).not.toBeInTheDocument();
      expect(await screen.findByText("The dialogue rhythm is close to the anchor's.")).toBeInTheDocument();
    });

    it("says the anchor was edited after it was set", async () => {
      mocks.listTree.mockResolvedValue(leaves);
      mocks.getRules.mockResolvedValue({ ...rules, anchor_node_id: "a1", anchor_version: 7 });
      mocks.compare.mockResolvedValue({
        anchor: { ...anchorInfo, content_version: 9, changed: true },
        comparison: { status: "ok", median_ratio: 1, density_ratio: 1, anchor: rhythm(42, 32, 4.5), target: rhythm(50, 29, 5) },
      });
      renderSection();
      expect(await screen.findByText(/edited after it was set \(v7 → v9\)/)).toBeInTheDocument();
    });

    it("suggests choosing an anchor when there is none, without choosing one", async () => {
      mocks.listTree.mockResolvedValue(leaves);
      renderSection();
      expect(await screen.findByText(/Pick a scene whose dialogue rhythm you like/)).toBeInTheDocument();
      expect(screen.getByLabelText("Style anchor")).toHaveValue("");
      expect(screen.queryByTestId("style-compare")).not.toBeInTheDocument();
    });

    it("saves the chosen anchor and shows the version the engine recorded", async () => {
      mocks.listTree.mockResolvedValue(leaves);
      mocks.setRules.mockResolvedValue({ ...rules, anchor_node_id: "a1", anchor_version: 7 });
      renderSection();
      const select = await screen.findByLabelText("Style anchor");
      await screen.findByRole("option", { name: "Ep 1" });
      fireEvent.change(select, { target: { value: "a1" } });
      fireEvent.click(screen.getByRole("button", { name: "Save rules" }));
      await waitFor(() => expect(mocks.setRules).toHaveBeenCalledWith(expect.objectContaining({ anchor_node_id: "a1" })));
      expect(mocks.setRules.mock.calls[0][0]).not.toHaveProperty("anchor_version");
      expect(await screen.findByTestId("style-anchor-current")).toHaveTextContent("v7");
    });

    it("recommends a look when the scene runs shorter and denser than the anchor", async () => {
      mocks.listTree.mockResolvedValue(leaves);
      mocks.getRules.mockResolvedValue({ ...rules, anchor_node_id: "a1", anchor_version: 7 });
      mocks.compare.mockResolvedValue({
        anchor: anchorInfo,
        comparison: { status: "review", median_ratio: 0.52, density_ratio: 2.42, anchor: rhythm(42, 32, 4.51, 2), target: rhythm(128, 16.5, 10.9, 9) },
      });
      renderSection();
      expect(await screen.findByText("Lines are shorter and denser than the anchor's (length 52%, density 2.4×). Worth a look.")).toBeInTheDocument();
      expect(screen.getByText("128")).toBeInTheDocument();
      expect(mocks.compare).toHaveBeenCalledWith("p", "n1");
    });

    it("says why a comparison is unavailable", async () => {
      mocks.listTree.mockResolvedValue(leaves);
      mocks.getRules.mockResolvedValue({ ...rules, anchor_node_id: "gone", anchor_version: 7 });
      mocks.compare.mockResolvedValue({
        anchor: null,
        comparison: { status: "unavailable", reason: "anchor_deleted", median_ratio: null, density_ratio: null, anchor: rhythm(0, null, 0), target: rhythm(5, 10, 3) },
      });
      renderSection();
      expect(await screen.findByText(/anchor scene was deleted/)).toBeInTheDocument();
    });

    it("explains a small sample with the numbers it did measure", async () => {
      mocks.listTree.mockResolvedValue(leaves);
      mocks.getRules.mockResolvedValue({ ...rules, anchor_node_id: "a1", anchor_version: 7 });
      mocks.compare.mockResolvedValue({
        anchor: anchorInfo,
        comparison: { status: "unavailable", reason: "small_sample", median_ratio: null, density_ratio: null, anchor: rhythm(42, 32, 4.5), target: rhythm(6, 10, 3) },
      });
      renderSection();
      expect(await screen.findByText(/at least 20 dialogue paragraphs/)).toBeInTheDocument();
    });
  });

  describe("correction examples", () => {
    const row = (id: string, status: string, extra: Record<string, unknown> = {}) => ({
      id, project_id: "p", node_id: "a1", source_version: 7, before: `before ${id}`, after: `after ${id}`,
      reason: `reason ${id}`, scene_type: "dialogue", status, author: "agent", created_at: 1, decided_at: 0, ...extra,
    });

    it("shows each status with the buttons that apply, reason first", async () => {
      mocks.listTree.mockResolvedValue(leaves);
      mocks.listCorrections.mockResolvedValue([
        row("p1", "proposed"), row("a1x", "approved"), row("w1", "withdrawn"), row("r1", "rejected"),
      ]);
      renderSection();
      const proposed = await screen.findByTestId("correction-p1");
      expect(within(proposed).getByText("reason p1")).toBeInTheDocument();
      expect(proposed).toHaveTextContent("before p1 → after p1");
      expect(proposed).toHaveTextContent("Ep 1 v7");
      expect(within(proposed).getByRole("button", { name: "Approve" })).toBeInTheDocument();
      expect(within(proposed).getByRole("button", { name: "Reject" })).toBeInTheDocument();
      expect(proposed.textContent!.indexOf("reason p1")).toBeLessThan(proposed.textContent!.indexOf("before p1"));
      const approved = screen.getByTestId("correction-a1x");
      expect(within(approved).getByRole("button", { name: "Withdraw" })).toBeInTheDocument();
      expect(within(approved).queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();
      const withdrawn = screen.getByTestId("correction-w1");
      expect(within(withdrawn).getByRole("button", { name: "Approve again" })).toBeInTheDocument();
      const rejected = screen.getByTestId("correction-r1");
      expect(within(rejected).queryByRole("button", { name: "Approve again" })).not.toBeInTheDocument();
      expect(within(rejected).getByRole("button", { name: "Delete" })).toBeInTheDocument();
    });

    it("sends one id and one decision per click, scoped to this work", async () => {
      mocks.listCorrections.mockResolvedValue([row("p1", "proposed"), row("a1x", "approved")]);
      mocks.decideCorrection.mockResolvedValue(row("p1", "approved"));
      renderSection();
      fireEvent.click(within(await screen.findByTestId("correction-p1")).getByRole("button", { name: "Approve" }));
      await waitFor(() => expect(mocks.decideCorrection).toHaveBeenCalledWith("p", "p1", "approve"));
      fireEvent.click(within(screen.getByTestId("correction-p1")).getByRole("button", { name: "Reject" }));
      await waitFor(() => expect(mocks.decideCorrection).toHaveBeenCalledWith("p", "p1", "reject"));
      fireEvent.click(within(screen.getByTestId("correction-a1x")).getByRole("button", { name: "Withdraw" }));
      await waitFor(() => expect(mocks.decideCorrection).toHaveBeenCalledWith("p", "a1x", "withdraw"));
      expect(mocks.decideCorrection).toHaveBeenCalledTimes(3);
    });

    it("deletes one example", async () => {
      mocks.listCorrections.mockResolvedValue([row("r1", "rejected")]);
      mocks.deleteCorrection.mockResolvedValue({ ok: true });
      renderSection();
      fireEvent.click(within(await screen.findByTestId("correction-r1")).getByRole("button", { name: "Delete" }));
      await waitFor(() => expect(mocks.deleteCorrection).toHaveBeenCalledWith("p", "r1"));
    });

    it("adds an example only when before, after and reason are filled in", async () => {
      mocks.addCorrection.mockResolvedValue(row("n1", "approved", { author: "writer" }));
      renderSection();
      const add = await screen.findByRole("button", { name: "Add example" });
      expect(add).toBeDisabled();
      fireEvent.change(screen.getByLabelText("Before"), { target: { value: "He was sad." } });
      fireEvent.change(screen.getByLabelText("After"), { target: { value: "He looked out the window." } });
      expect(add).toBeDisabled();
      fireEvent.change(screen.getByLabelText("Why"), { target: { value: "  show it in action  " } });
      fireEvent.change(screen.getByLabelText("Scene type"), { target: { value: "monologue" } });
      expect(add).toBeEnabled();
      fireEvent.click(add);
      await waitFor(() => expect(mocks.addCorrection).toHaveBeenCalledWith({
        project_id: "p", before: "He was sad.", after: "He looked out the window.", reason: "show it in action", scene_type: "monologue",
      }));
      await waitFor(() => expect(screen.getByLabelText("Before")).toHaveValue(""));
    });

    it("reloads when an agent proposes one, and on the engine's own change event", async () => {
      renderSection();
      await screen.findByRole("button", { name: "Add example" });
      expect(mocks.listCorrections).toHaveBeenCalledTimes(1);
      await act(async () => {
        mocks.listeners.get("mcp-changed")?.({ payload: { project_id: "p", tool: "linetta_propose_correction" } });
      });
      await waitFor(() => expect(mocks.listCorrections).toHaveBeenCalledTimes(2));
      await act(async () => {
        mocks.listeners.get("mcp-changed")?.({ payload: { project_id: "other", tool: "linetta_propose_correction" } });
      });
      expect(mocks.listCorrections).toHaveBeenCalledTimes(2);
      await act(async () => { mocks.listeners.get("style-corrections-changed")?.({ payload: { project_id: "p" } }); });
      await waitFor(() => expect(mocks.listCorrections).toHaveBeenCalledTimes(3));
    });
  });
});

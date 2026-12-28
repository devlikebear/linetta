import { ReasonNote, useWriterNotes } from "./WriterNotes";
import type { Change } from "../lib/writerTools";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ChevronDown, ChevronLeft, ChevronRight, ChevronUp, CornerDownLeft } from "lucide-react";

import { localeForLanguage, useI18n } from "../lib/i18n";
import { snapshots } from "../lib/rpc";
import { rpcErrorMessage } from "../lib/rpcMessage";
import { diffParagraphs, type DiffParagraph } from "../lib/textDiff";
import type { NodeRow, SnapshotCurrentComparison, SnapshotEntry } from "../lib/types";
import "./HistoryView.css";

interface Props {
  /** The scene open in the manuscript: its versions, against its text now. */
  nodeId: string;
  /** Moves when the scene gained a version, or something other than typing
   *  replaced its text. */
  versionsKey: string;
  /** Moves when the manuscript is saved. */
  savedAt: number | null;
  /** A version someone asked for, such as an agent's reply. The nonce makes
   *  asking for the same one again a new request. */
  request: { nodeId: string; snapshotId: string; nonce: number } | null;
  /** Saves what is still in the editor, so "now" is what is on screen. */
  flush: () => Promise<void>;
  confirm: (message: string) => Promise<boolean>;
  /** Shows a paragraph of the text now in the manuscript. */
  onReveal: (paragraph: number) => void;
  onRevert?: (comparison: SnapshotCurrentComparison, change: Change) => Promise<void>;
  onRestored: (node: NodeRow) => void;
}

/** What changed in the open scene since one of its versions. The same view
 *  serves version history and what an agent's reply changed: both are an
 *  earlier text beside the one on screen. */
export function HistoryView({ nodeId, versionsKey, savedAt, request, flush, confirm, onReveal, onRestored, onRevert }: Props) {
  const { t, language } = useI18n();
  const notes = useWriterNotes();
  const locale = localeForLanguage(language);
  const [entries, setEntries] = useState<SnapshotEntry[] | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [comparison, setComparison] = useState<SnapshotCurrentComparison | null>(null);
  const [showAll, setShowAll] = useState(false);
  const [activeChange, setActiveChange] = useState(0);
  const [restoring, setRestoring] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const changeRefs = useRef(new Map<number, HTMLElement>());
  const flushRef = useRef(flush);
  flushRef.current = flush;
  const tRef = useRef(t);
  tRef.current = t;

  const wanted = request?.nodeId === nodeId ? request : null;
  const wantedId = wanted?.snapshotId ?? null;
  const wantedNonce = wanted?.nonce ?? 0;

  useEffect(() => {
    setEntries(null);
    setSelectedId(null);
    setComparison(null);
  }, [nodeId]);

  useEffect(() => {
    let cancelled = false;
    setError(null);
    flushRef.current()
      .then(() => snapshots.listForNode(nodeId))
      .then((list) => {
        if (cancelled) return;
        setEntries(list);
        // The newest version that differs is what the last round of work
        // started from, which is what someone opening this came to see.
        setSelectedId((prev) =>
          prev && list.some((e) => e.id === prev)
            ? prev
            : (list.find((e) => !e.same_as_current) ?? list[0])?.id ?? null);
      })
      .catch((e) => { if (!cancelled) setError(rpcErrorMessage(e, tRef.current)); });
    return () => { cancelled = true; };
  }, [nodeId, versionsKey]);

  useEffect(() => {
    if (wantedId) setSelectedId(wantedId);
  }, [wantedId, wantedNonce]);

  useEffect(() => {
    setActiveChange(0);
  }, [selectedId]);

  useEffect(() => {
    if (!selectedId) return undefined;
    let cancelled = false;
    snapshots
      .compareCurrent(selectedId)
      .then((got) => {
        if (cancelled) return;
        setError(null);
        setComparison(got);
      })
      .catch((e) => { if (!cancelled) setError(rpcErrorMessage(e, tRef.current)); });
    return () => { cancelled = true; };
  }, [selectedId, savedAt, versionsKey, wantedNonce]);

  const shown = comparison && comparison.snapshot_id === selectedId && comparison.node_id === nodeId ? comparison : null;
  const blocks = useMemo(() => (shown ? diffParagraphs(shown.before, shown.after) : []), [shown]);
  const changeCount = blocks.filter((b) => b.kind === "change").length;

  // A version that only repeats the one before it adds nothing to choose.
  const choices = useMemo(
    () => (entries ?? []).filter((e) => !e.same_as_older || e.id === selectedId || notes?.values[`version:${e.id}`]),
    [entries, selectedId, notes],
  );
  const days = useMemo(() => {
    const out: { day: string; rows: SnapshotEntry[] }[] = [];
    for (const e of choices) {
      const day = new Date(e.created_at).toLocaleDateString(locale, {
        year: "numeric", month: "long", day: "numeric", weekday: "short",
      });
      const last = out[out.length - 1];
      if (last?.day === day) last.rows.push(e);
      else out.push({ day, rows: [e] });
    }
    return out;
  }, [choices, locale]);
  const position = choices.findIndex((e) => e.id === selectedId);

  // The day is named on the option too, unless it is today: a closed list
  // shows the option alone, without the group it is under.
  const optionLabel = (e: SnapshotEntry) => {
    const at = new Date(e.created_at);
    const time = { hour: "2-digit", minute: "2-digit", hour12: false } as const;
    return t("version.option", {
      time: at.toDateString() === new Date().toDateString()
        ? at.toLocaleTimeString(locale, time)
        : at.toLocaleString(locale, { month: "short", day: "numeric", ...time }),
      reason: [t(`version.reason.${e.reason}`), notes?.values[`version:${e.id}`]].filter(Boolean).join(" · "),
    });
  };

  const goToChange = useCallback((index: number) => {
    setActiveChange(index);
    changeRefs.current.get(index)?.scrollIntoView({ block: "center", behavior: "smooth" });
  }, []);

  const restore = async () => {
    if (!selectedId || !(await confirm(t("version.restoreConfirm")))) return;
    setRestoring(true);
    setError(null);
    try {
      // Whatever was typed last belongs in the version the restore keeps.
      await flush();
      onRestored(await snapshots.restore(selectedId));
    } catch (e) {
      setError(rpcErrorMessage(e, t));
    } finally {
      setRestoring(false);
    }
  };

  if (entries && entries.length === 0) {
    return <p className="side-pane-note">{t("version.empty")}</p>;
  }

  let changeIndex = -1;
  const side = (paragraphs: DiffParagraph[], kind: "removed" | "added") =>
    paragraphs.map((p) => (
      <p key={`${kind}-${p.n}`} className={`hv-text is-${kind}`}>
        <span className="hv-sign" role="img" aria-label={t(`version.${kind}`)}>{kind === "removed" ? "−" : "+"}</span>
        <span>
          {p.segments.map((s, i) => (s.changed ? <mark key={i}>{s.text}</mark> : <span key={i}>{s.text}</span>))}
        </span>
      </p>
    ));

  return (
    <>
      <div className="side-pane-bar">
        <select
          value={selectedId ?? ""}
          aria-label={t("version.choose")}
          onChange={(e) => setSelectedId(e.target.value)}
          data-testid="history-select"
        >
          {days.map((d) => (
            <optgroup key={`${d.day}:${d.rows[0].id}`} label={d.day}>
              {d.rows.map((e) => <option key={e.id} value={e.id}>{optionLabel(e)}</option>)}
            </optgroup>
          ))}
        </select>
        <button
          type="button"
          className="side-pane-icon"
          disabled={position < 0 || position >= choices.length - 1}
          onClick={() => setSelectedId(choices[position + 1].id)}
          title={t("version.older")}
          aria-label={t("version.older")}
        >
          <ChevronLeft size={16} />
        </button>
        <button
          type="button"
          className="side-pane-icon"
          disabled={position <= 0}
          onClick={() => setSelectedId(choices[position - 1].id)}
          title={t("version.newer")}
          aria-label={t("version.newer")}
        >
          <ChevronRight size={16} />
        </button>
      </div>
      {selectedId && <ReasonNote noteKey={`version:${selectedId}`} />}
      {shown && changeCount > 0 ? (
        <div className="hv-summary">
          <span className="hv-count" data-testid="history-count">{t("version.changes", { count: changeCount })}</span>
          <span className="hv-sides">{t("version.compare.sides")}</span>
          <label className="hv-all">
            <input type="checkbox" checked={showAll} onChange={(e) => setShowAll(e.target.checked)} />
            {t("version.showAll")}
          </label>
          <button
            type="button"
            className="side-pane-icon"
            disabled={activeChange <= 0}
            onClick={() => goToChange(activeChange - 1)}
            title={t("version.prevChange")}
            aria-label={t("version.prevChange")}
          >
            <ChevronUp size={16} />
          </button>
          <button
            type="button"
            className="side-pane-icon"
            disabled={activeChange >= changeCount - 1}
            onClick={() => goToChange(activeChange + 1)}
            title={t("version.nextChange")}
            aria-label={t("version.nextChange")}
          >
            <ChevronDown size={16} />
          </button>
        </div>
      ) : null}
      <div className="panel-scroll">
        {error ? <p className="side-pane-note is-error" role="alert">{error}</p> : null}
        {!shown ? (
          error ? null : <p className="side-pane-note">{t("version.compare.loading")}</p>
        ) : changeCount === 0 ? (
          <p className="side-pane-note">{t("version.compare.same")}</p>
        ) : (
          <div className="hv-diff" role="region" aria-label={t("version.compare.diffLabel")}>
            {blocks.map((block, i) => {
              if (block.kind === "same") {
                return showAll ? (
                  <div key={i} className="hv-same">
                    {block.paragraphs.map((p) => <p key={p.n}>{p.text}</p>)}
                  </div>
                ) : (
                  <p key={i} className="hv-fold">{t("version.unchanged", { count: block.paragraphs.length })}</p>
                );
              }
              const index = ++changeIndex;
              const at = Math.min(block.at, shown.after.length);
              return (
                <section
                  key={i}
                  className={`hv-change${index === activeChange ? " is-active" : ""}`}
                  data-testid="history-change"
                  ref={(el) => {
                    if (el) changeRefs.current.set(index, el);
                    else changeRefs.current.delete(index);
                  }}
                >
                  {at > 0 ? (
                    <button
                      type="button"
                      className="hv-goto"
                      title={t("version.goTo", { n: at })}
                      aria-label={t("version.goTo", { n: at })}
                      onClick={() => {
                        setActiveChange(index);
                        onReveal(at);
                      }}
                    >
                      <CornerDownLeft size={12} aria-hidden="true" /> {at}
                    </button>
                  ) : null}
                  {side(block.before, "removed")}
                  {side(block.after, "added")}
                  {onRevert && <button type="button" className="btn ghost sm" disabled={restoring}
                    onClick={async () => {
                      setRestoring(true);
                      setError(null);
                      try {
                        await onRevert(shown, block);
                        setActiveChange(Math.max(0, index - 1));
                      } catch (e) {
                        setError(rpcErrorMessage(e, t));
                      } finally {
                        setRestoring(false);
                      }
                    }}>{t("writer.revert")}</button>}
                </section>
              );
            })}
          </div>
        )}
      </div>
      <div className="panel-foot">
        <span className="spacer" />
        <button
          type="button"
          className="btn ghost sm"
          onClick={() => void restore()}
          disabled={restoring || !shown || changeCount === 0}
        >
          {restoring ? t("version.restoring") : t("version.restore")}
        </button>
      </div>
    </>
  );
}

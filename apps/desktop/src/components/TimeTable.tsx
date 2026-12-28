import { useEffect, useMemo, useState } from "react";
import { ledger as ledgerApi } from "../lib/rpc";
import type { KnowsScene, StoryTime, TimeFact, TimeRow } from "../lib/types";
import { useWriterNotes } from "./WriterNotes";
import { weekday } from "../lib/writerTools";
import { localeForLanguage, useI18n } from "../lib/i18n";
import { rpcErrorMessage } from "../lib/rpcMessage";

/** How long it has been since each event, scene by scene (longform Phase 8).
 *  Rows are the events an elapsed fact points at, and below them the ages
 *  written in years; columns are the scenes that recorded one. A conflict the
 *  engine found is marked as one. A big jump between scenes whose story date
 *  is not known is only shown: the prose may say the time passed. */

interface Props {
  projectId: string;
  /** Changes whenever the ledger was reloaded, so the table follows edits. */
  version?: unknown;
  onOpenNode?: (nodeId: string) => void;
}

export function TimeTable({ projectId, version, onOpenNode }: Readonly<Props>) {
  const { t, language } = useI18n();
  const locale = localeForLanguage(language);
  const notes = useWriterNotes();
  const first = notes?.values.weekday ?? "";
  const [open, setOpen] = useState(false);
  const [byStory, setByStory] = useState(false);
  const [data, setData] = useState<StoryTime | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [reload, setReload] = useState(0);

  useEffect(() => {
    // Fetched only while unfolded: the section is closed most of the time.
    if (!open) return;
    let cancelled = false;
    ledgerApi.storyTime(projectId)
      .then((res) => { if (!cancelled) { setData(res); setError(null); } })
      .catch((err) => { if (!cancelled) setError(err); });
    return () => { cancelled = true; };
  }, [open, projectId, version, reload]);

  // Only the scenes something was recorded in: a long work has hundreds.
  const columns = useMemo(() => {
    if (!data) return [];
    const used = new Set<string>([...Object.keys(data.clocks ?? {}), ...Object.keys(data.moments ?? {})]);
    for (const row of [...data.events, ...data.ages]) {
      for (const f of row.facts) if (f.entry.planted_node_id) used.add(f.entry.planted_node_id);
    }
    const shown = data.scenes.filter((s) => used.has(s.node_id));
    if (!byStory) return shown;
    // The flashbacks nothing dates come last: they have no place in story time.
    const at = new Map((data.order ?? []).map((id, i) => [id, i]));
    const place = (s: KnowsScene) => at.get(s.node_id) ?? Infinity;
    return [...shown].sort((a, b) => (place(a) === place(b) ? 0 : place(a) - place(b)));
  }, [data, byStory]);
  const undated = new Set(data?.undated ?? []);
  const hasTimes = data != null && Object.keys({ ...data.clocks, ...data.moments }).length > 0;

  const empty = data != null && columns.length === 0 && data.events.length === 0 && data.ages.length === 0;
  return (
    <details className="sec es-field knows-table time-table" onToggle={(e) => setOpen((e.currentTarget as HTMLDetailsElement).open)}>
      <summary>{t("time.title")}</summary>
      {notes && <label>{t("writer.weekday")} <select value={first} onChange={e => notes.save("weekday", e.target.value)}>
        <option value="">—</option>
        {Array.from({ length: 7 }, (_, i) => <option key={i} value={i}>{weekday(1, String(i), locale)}</option>)}
      </select></label>}
      <p className="style-hint">{t("time.hint")}</p>
      {error != null && <p role="alert">{rpcErrorMessage(error, t)}</p>}
      <label>{t("time.order")} <select value={byStory ? "story" : "reading"} onChange={(e) => setByStory(e.target.value === "story")}>
        <option value="reading">{t("time.orderReading")}</option>
        <option value="story">{t("time.orderStory")}</option>
      </select></label>
      <button type="button" className="btn ghost sm" onClick={() => setReload((n) => n + 1)}>{t("time.refresh")}</button>
      {empty && <p className="style-hint">{t("time.empty")}</p>}
      {data != null && !empty && (
        <div className="knows-scroll">
          <table>
            <thead>
              <tr>
                <th scope="col">{t("time.event")}</th>
                {columns.map((s) => (
                  <th key={s.node_id} scope="col" data-flashback={s.flashback ? "yes" : undefined}>
                    <button type="button" className="ledger-where" onClick={() => onOpenNode?.(s.node_id)}>{sceneLabel(s)}</button>
                    {s.flashback && <span className="time-flashback" title={t("time.flashbackHint")}>{t(undated.has(s.node_id) ? "time.flashbackUndated" : "time.flashback")}</span>}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {hasTimes && (
                <tr className="knows-reader">
                  <th scope="row">{t("time.clock")}</th>
                  {columns.map((s) => {
                    const day = data.clocks[s.node_id];
                    const moment = data.moments?.[s.node_id];
                    return (
                      <td key={s.node_id}>
                        {day == null ? "" : t("time.day", { n: fmt(day) }) + suffix(day, first, locale)}
                        {moment && <span className="time-num">{moment}</span>}
                      </td>
                    );
                  })}
                </tr>
              )}
              {data.events.map((row) => (
                <Row key={row.event?.id ?? row.subject} row={row} columns={columns} unit="days" first={first} />
              ))}
              {data.ages.length > 0 && (
                <tr className="time-ages">
                  <th scope="rowgroup" colSpan={columns.length + 1}>{t("time.age")}</th>
                </tr>
              )}
              {data.ages.map((row) => <Row key={`age-${row.subject}`} row={row} columns={columns} unit="years" />)}
            </tbody>
          </table>
        </div>
      )}
    </details>
  );
}

function suffix(day: number, first: string, locale: string) {
  const label = weekday(day, first, locale);
  return label ? " · " + label : "";
}

function Row({ row, columns, unit, first = "" }: Readonly<{ first?: string; row: TimeRow; columns: KnowsScene[]; unit: "days" | "years" }>) {
  const { t, language } = useI18n();
  const locale = localeForLanguage(language);
  const at = new Map<string, TimeFact[]>();
  for (const f of row.facts) {
    const id = f.entry.planted_node_id ?? "";
    at.set(id, [...(at.get(id) ?? []), f]);
  }
  const eventDay = row.event?.value_num;
  return (
    <tr>
      <th scope="row">
        {row.subject}
        {eventDay != null && <span className="ledger-where">{t("time.eventDay", { n: fmt(eventDay) })}{suffix(eventDay, first, locale)}</span>}
      </th>
      {columns.map((s) => {
        const facts = at.get(s.node_id);
        if (!facts) return <td key={s.node_id} data-time="none" />;
        return <Cell key={s.node_id} facts={facts} unit={unit} first={first} eventDay={eventDay} />;
      })}
    </tr>
  );
}

function Cell({ facts, unit, first, eventDay }: Readonly<{ first: string; eventDay?: number; facts: TimeFact[]; unit: "days" | "years" }>) {
  const { t, language } = useI18n();
  const locale = localeForLanguage(language);
  const conflicts = facts.flatMap((f) => f.conflicts ?? []);
  const jump = facts.find((f) => (f.previous?.jump_days ?? 0) > 0)?.previous;
  const state = conflicts.length > 0 ? "conflict" : jump ? "jump" : facts.every((f) => f.entry.value_num == null) ? "uncompared" : "ok";
  const title = conflicts.length > 0
    ? conflicts.map((c) => c.reason).join("\n")
    : jump
      ? t("time.jumpTitle", { days: fmt(jump.jump_days ?? 0), scenes: String(jump.scenes_between ?? 0) })
      : state === "uncompared" ? t("time.uncompared") : undefined;
  return (
    <td data-time={state} title={title}>
      {facts.map((f) => (
        <span key={f.entry.id} className="time-value">
          {f.entry.body}
          {f.entry.value_num != null && (
            <span className="time-num">{t(unit === "years" ? "time.years" : "time.day", { n: fmt(f.entry.value_num) })}{unit === "days" && eventDay != null && suffix(eventDay + f.entry.value_num, first, locale)}</span>
          )}
        </span>
      ))}
      {conflicts.map((c, i) => <span key={i} className="time-note">{c.reason}</span>)}
      {conflicts.length === 0 && jump && (
        <span className="time-note">{t("time.jump", { days: fmt(jump.jump_days ?? 0) })}</span>
      )}
    </td>
  );
}

function fmt(n: number): string {
  return Number.isInteger(n) ? n.toLocaleString() : n.toFixed(1);
}

function sceneLabel(s: KnowsScene): string {
  return s.parent_label ? `${s.parent_label} · ${s.label}` : s.label;
}

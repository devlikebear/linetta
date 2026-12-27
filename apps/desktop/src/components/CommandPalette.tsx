import { useEffect, useMemo, useRef, useState } from "react";
import { AlignLeft, ArrowRight, FileText, Search, UserRound } from "lucide-react";
import { useI18n } from "../lib/i18n";
import "./CommandPalette.css";

export interface Command {
  id: string;
  section: string;
  label: string;
  hint?: string;          // right-side text (shortcut hint, etc.)
  keywords?: string[];
  disabled?: boolean;
  /** What the row leads to; a plain command when left out. */
  icon?: "scene" | "record" | "text";
  run: () => void | Promise<void>;
}

interface Props {
  open: boolean;
  onClose: () => void;
  commands: Command[];
  /** Finds more than commands for what was typed. Shown under them. */
  find?: (query: string) => Promise<Command[]>;
}

const FIND_DEBOUNCE_MS = 140;
const ICONS = { scene: FileText, record: UserRound, text: AlignLeft } as const;

/** The part of a found sentence around the word looked for, with it marked. */
function excerpt(text: string, query: string) {
  const at = text.toLowerCase().indexOf(query.toLowerCase());
  if (at < 0) return text;
  const start = Math.max(0, at - 14);
  return (
    <>
      {start > 0 ? "…" : ""}{text.slice(start, at)}
      <mark>{text.slice(at, at + query.length)}</mark>
      {text.slice(at + query.length)}
    </>
  );
}

function groupBySection(rows: Command[]): Array<{ section: string; items: Command[] }> {
  const groups = new Map<string, Command[]>();
  for (const row of rows) {
    const items = groups.get(row.section);
    if (items) items.push(row);
    else groups.set(row.section, [row]);
  }
  return [...groups].map(([section, items]) => ({ section, items }));
}

export function CommandPalette({ open, onClose, commands, find }: Props) {
  const { t } = useI18n();
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const [found, setFound] = useState<Command[]>([]);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (open) {
      setQuery("");
      setActive(0);
      window.setTimeout(() => inputRef.current?.focus(), 0);
    }
  }, [open]);

  useEffect(() => {
    const q = query.trim();
    if (!open || !find || !q) {
      setFound([]);
      return;
    }
    let cancelled = false;
    const timer = window.setTimeout(() => {
      find(q).then(
        (rows) => { if (!cancelled) setFound(rows); },
        () => { if (!cancelled) setFound([]); },
      );
    }, FIND_DEBOUNCE_MS);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [find, open, query]);

  const listed = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return commands;
    const matching = commands.filter((c) => {
      const haystack = [c.label, c.section, c.hint ?? "", ...(c.keywords ?? [])]
        .join(" ")
        .toLowerCase();
      return haystack.includes(q);
    });
    return [...matching, ...found];
  }, [commands, found, query]);
  // The order on screen, so the arrows and Enter follow what is seen.
  const filtered = useMemo(() => groupBySection(listed).flatMap((g) => g.items), [listed]);

  useEffect(() => {
    listRef.current?.querySelector(".palette-row.active")?.scrollIntoView?.({ block: "nearest" });
  }, [active]);

  useEffect(() => {
    if (active >= filtered.length) setActive(0);
  }, [filtered, active]);

  if (!open) return null;

  const runIndex = (i: number) => {
    const c = filtered[i];
    if (!c || c.disabled) return;
    onClose();
    Promise.resolve(c.run()).catch((e) => console.error("palette command failed:", e));
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      onClose();
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      setActive((i) => Math.min(filtered.length - 1, i + 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setActive((i) => Math.max(0, i - 1));
    } else if (e.key === "Enter") {
      e.preventDefault();
      runIndex(active);
    }
  };

  // Group by section, each heading once, and number the rows as they are drawn.
  const groups = groupBySection(filtered);

  let globalIdx = -1;

  return (
    <div className="backdrop top" onClick={onClose}>
      <div className="palette" onClick={(e) => e.stopPropagation()} onKeyDown={onKeyDown}>
        <div className="palette-input-wrap">
          <span className="ic"><Search size={19} /></span>
          <input
            ref={inputRef}
            className="palette-input"
            placeholder={t("workspace.command.searchPlaceholder")}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </div>
        <div ref={listRef} className="palette-list">
          {groups.length === 0 && <p className="palette-empty">{t("workspace.command.noResults")}</p>}
          {groups.map((g) => (
            <div key={g.section} className="palette-group">
              <p className="palette-section">{g.section}</p>
              {g.items.map((c) => {
                globalIdx++;
                const isActive = globalIdx === active;
                const idx = globalIdx;
                const Icon = c.icon ? ICONS[c.icon] : ArrowRight;
                return (
                  <button
                    key={c.id}
                    className={`palette-row${isActive ? " active" : ""}${c.disabled ? " disabled" : ""}`}
                    onMouseMove={() => setActive(idx)}
                    onClick={() => runIndex(idx)}
                    disabled={c.disabled}
                  >
                    <span className="pic"><Icon size={16} /></span>
                    <span className={`palette-label${c.icon === "text" ? " is-text" : ""}`}>
                      {c.icon ? excerpt(c.label, query.trim()) : c.label}
                    </span>
                    {c.hint && <span className="palette-hint">{c.hint}</span>}
                  </button>
                );
              })}
            </div>
          ))}
        </div>
        <div className="palette-foot">
          <span><span className="kbd">↑↓</span> {t("workspace.command.move")}</span>
          <span><span className="kbd">↵</span> {t("workspace.command.run")}</span>
          <span><span className="kbd">esc</span> {t("common.close")}</span>
        </div>
      </div>
    </div>
  );
}

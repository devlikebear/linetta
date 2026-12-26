import type { AnyExtension } from "@tiptap/core";
import { useEffect, useRef, useState } from "react";
import { BookOpenText, Minimize2, Pencil } from "lucide-react";
import "./ZenMode.css";
import { TiptapEditor, type TiptapHandle } from "./editor/Tiptap";
import { localeForLanguage, useI18n } from "../lib/i18n";
import type { CharCountBasis, Note } from "../lib/types";

interface Props {
  initialDoc: object;
  /** The scene, whose place on screen ZEN shares with the workspace editor. */
  sceneId?: string;
  initialSelection?: { from: number; to: number } | null;
  charCount: number;
  episodeCharCount?: number;
  sceneLabel: string;
  /** Target character count for the progress bar; 0 disables the bar. */
  target?: number;
  /** The workspace editor's extension list (`sceneEditorExtensions`), so Zen
   *  reads the same nodes the scene was written with. */
  extensions: AnyExtension[];
  onChange: (doc: object) => void;
  onCharCount: (n: number) => void;
  charCountBasis?: CharCountBasis;
  onManualSave: (doc: object) => void;
  onMountEditor?: (handle: TiptapHandle | null) => void;
  onExit: () => void;
  /** Reading mode, shared with the workspace. */
  reading?: boolean;
  onToggleReading?: () => void;
  notes?: Note[];
}

export function ZenMode({
  initialDoc,
  sceneId,
  initialSelection,
  charCount,
  episodeCharCount,
  sceneLabel,
  target = 0,
  extensions,
  onChange,
  onCharCount,
  charCountBasis,
  onManualSave,
  onMountEditor,
  onExit,
  reading = false,
  onToggleReading,
  notes,
}: Props) {
  const { language, t } = useI18n();
  const locale = localeForLanguage(language);
  const [showBar, setShowBar] = useState(false);
  const editorRef = useRef<TiptapHandle | null>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const hideTimer = useRef<number | null>(null);

  // ESC and Cmd+Period exit.
  useEffect(() => {
    const handler = (e: KeyboardEvent) => {
      const isMac = navigator.platform.toLowerCase().includes("mac");
      const mod = isMac ? e.metaKey : e.ctrlKey;
      if (e.key === "Escape") {
        e.preventDefault();
        onExit();
      } else if (mod && e.key === ".") {
        e.preventDefault();
        onExit();
      }
    };
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
  }, [onExit]);

  // Restore the saved selection (or focus the end) immediately on mount.
  useEffect(() => {
    window.requestAnimationFrame(() => {
      if (initialSelection) {
        editorRef.current?.setSelection(initialSelection);
      } else {
        editorRef.current?.focus();
      }
    });
    // We intentionally only fire this once on mount; initialSelection is a
    // snapshot at entry time and must not retrigger restores while typing.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Nothing takes focus while reading, so the page does: Space and the arrows
  // scroll it, instead of pressing whichever button was used last.
  useEffect(() => {
    if (reading) scrollRef.current?.focus({ preventScroll: true });
  }, [reading]);

  // Hover top 8px → flash progress bar for 2s.
  const onPointerMove = (e: React.PointerEvent) => {
    if (e.clientY > 8) return;
    setShowBar(true);
    if (hideTimer.current != null) window.clearTimeout(hideTimer.current);
    hideTimer.current = window.setTimeout(() => setShowBar(false), 2000);
  };

  const progressCount = target > 0 ? episodeCharCount ?? charCount : charCount;
  const progressPercent =
    target > 0 ? Math.min(100, Math.round((progressCount / target) * 100)) : 0;
  const statusText = target > 0
    ? t("workspace.zenEpisodeStatus", {
      count: progressCount.toLocaleString(locale),
      target: target.toLocaleString(locale),
      scene: sceneLabel,
    })
    : t("workspace.zenStatus", { count: charCount.toLocaleString(locale), scene: sceneLabel });

  return (
    <div className="zen-overlay" onPointerMove={onPointerMove}>
      {showBar && target > 0 && (
        <div className="zen-progress">
          <div className="zen-progress-fill" style={{ width: `${progressPercent}%` }} />
        </div>
      )}
      <div className="zen-bar">
        <span>ZEN</span>
        <span>{statusText}</span>
        {/* Esc is the keyboard's way out; a touch screen has no Esc. */}
        <div className="zen-actions">
          {onToggleReading && (
            <button type="button" className="zen-exit" onClick={onToggleReading} data-testid="zen-reading-toggle">
              {reading ? <Pencil size={14} /> : <BookOpenText size={14} />} {t(reading ? "workspace.reading.edit" : "workspace.reading.read")}
            </button>
          )}
          <button type="button" className="zen-exit" onClick={onExit}>
            <Minimize2 size={14} /> {t("workspace.zenExit")}
          </button>
        </div>
      </div>
      <div className="zen-col" ref={scrollRef} tabIndex={reading ? -1 : undefined}>
        <TiptapEditor
          ref={(h) => {
            editorRef.current = h;
            onMountEditor?.(h);
          }}
          initialDoc={initialDoc}
          positionKey={sceneId}
          extensions={extensions}
          contentErrorNotice={t("editor.contentUnreadable")}
          placeholder={t("editor.placeholder")}
          onChange={onChange}
          onCharCount={onCharCount}
          charCountBasis={charCountBasis}
          onManualSave={onManualSave}
          readOnly={reading}
          notes={notes}
        />
      </div>
    </div>
  );
}

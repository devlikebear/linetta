import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import type { AnyExtension } from "@tiptap/core";
import { SquareArrowOutUpLeft } from "lucide-react";

import { useEngineEvent } from "../hooks/useEngineEvent";
import type { McpChangedPayload } from "../hooks/useMcpChanges";
import { useI18n } from "../lib/i18n";
import { nodes } from "../lib/rpc";
import { rpcErrorMessage } from "../lib/rpcMessage";
import { TiptapEditor } from "./editor/Tiptap";

export interface SceneChoice {
  id: string;
  label: string;
}

interface Props {
  /** Every scene of the work in reading order. */
  scenes: SceneChoice[];
  /** The scene to show; null, or one that is gone, asks for another. */
  nodeId: string | null;
  /** The scene open in the manuscript. */
  currentNodeId: string;
  /** Moves when the manuscript is saved, so its own text here keeps up. */
  savedAt: number | null;
  /** Saves what is still in the editor: the scene asked for may be the one
   *  the writer only just left. */
  flush: () => Promise<void>;
  extensions: AnyExtension[];
  onSelect: (nodeId: string) => void;
  /** Opens the shown scene in the manuscript. */
  onOpen: (nodeId: string) => void;
  onMentionDoubleClick: (entityId: string) => void;
}

interface Shown {
  nodeId: string;
  version: number;
  doc: object;
}

const ignoreChange = () => {};

/** Another scene to read while writing. It stays on the scene the writer
 *  chose, wherever the manuscript goes. */
export function ReferenceView({
  scenes, nodeId, currentNodeId, savedAt, flush, extensions, onSelect, onOpen, onMentionDoubleClick,
}: Props) {
  const { t } = useI18n();
  const [shown, setShown] = useState<Shown | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [revision, setRevision] = useState(0);
  const scrollRef = useRef<HTMLDivElement>(null);
  // Where the reader was, put back once new text for the same scene is drawn.
  const keepScrollRef = useRef(0);
  const shownIdRef = useRef<string | null>(null);
  const flushRef = useRef(flush);
  flushRef.current = flush;
  const exists = nodeId !== null && scenes.some((s) => s.id === nodeId);
  const target = exists ? nodeId : null;
  const ownSave = target === currentNodeId ? savedAt : null;

  useEffect(() => {
    if (!target) return undefined;
    let cancelled = false;
    setError(null);
    (shownIdRef.current === target ? Promise.resolve() : flushRef.current())
      .then(() => nodes.get(target))
      .then((n) => {
        if (cancelled) return;
        shownIdRef.current = n.id;
        const doc = JSON.parse(n.content_doc ?? `{"type":"doc","content":[{"type":"paragraph"}]}`) as object;
        setShown((prev) => {
          const same = prev?.nodeId === n.id;
          if (same && prev.version === (n.content_version ?? 0)) return prev;
          keepScrollRef.current = same ? scrollRef.current?.scrollTop ?? 0 : 0;
          return { nodeId: n.id, version: n.content_version ?? 0, doc };
        });
      })
      .catch((e) => {
        if (!cancelled) setError(rpcErrorMessage(e, t));
      });
    return () => { cancelled = true; };
  }, [target, ownSave, revision, t]);

  useEngineEvent<McpChangedPayload>("mcp-changed", (payload) => {
    if (target && payload?.node_ids?.includes(target)) setRevision((r) => r + 1);
  });

  const restoreScroll = useCallback(() => {
    if (scrollRef.current) scrollRef.current.scrollTop = keepScrollRef.current;
  }, []);
  useLayoutEffect(restoreScroll, [shown, restoreScroll]);

  const visible = shown && shown.nodeId === target ? shown : null;

  return (
    <>
      <div className="side-pane-bar">
        <select
          value={target ?? ""}
          aria-label={t("reference.choose")}
          onChange={(e) => onSelect(e.target.value)}
          data-testid="reference-select"
        >
          {target ? null : <option value="" disabled>{t("reference.choose")}</option>}
          {scenes.map((s) => (
            <option key={s.id} value={s.id}>
              {s.id === currentNodeId ? t("reference.writing", { label: s.label }) : s.label}
            </option>
          ))}
        </select>
        <button
          type="button"
          className="side-pane-icon"
          disabled={!target || target === currentNodeId}
          onClick={() => { if (target) onOpen(target); }}
          title={t("reference.open")}
          aria-label={t("reference.open")}
        >
          <SquareArrowOutUpLeft size={15} />
        </button>
      </div>
      <div className="panel-scroll" ref={scrollRef} data-testid="reference-scroll">
        {error ? <p className="side-pane-note is-error" role="alert">{error}</p> : null}
        {!target ? (
          <p className="side-pane-note">{t(nodeId ? "reference.gone" : "reference.empty")}</p>
        ) : visible ? (
          <div className="reference-col">
            <TiptapEditor
              key={`${visible.nodeId}:${visible.version}`}
              readOnly
              initialDoc={visible.doc}
              onChange={ignoreChange}
              extensions={extensions}
              contentErrorNotice={t("editor.contentUnreadable")}
              onReady={restoreScroll}
              onMentionDoubleClick={onMentionDoubleClick}
            />
          </div>
        ) : error ? null : (
          <p className="side-pane-note">{t("common.loading")}</p>
        )}
      </div>
    </>
  );
}

import { useEffect, useRef, useState, type ReactNode } from "react";
import { useI18n } from "../lib/i18n";
import { Pencil } from "../lib/icons";
import { toReadable } from "../lib/readableText";
import { Markdown } from "./agent/Markdown";
import "./ProseField.css";

/** Longer text is shown folded until the writer asks for the rest. */
const FOLD_OVER = 420;

/**
 * A long text the writer reads far more often than edits: laid out for reading
 * (toReadable), and the plain text in a box while it is being edited or is
 * still empty.
 */
export function ProseField({ title, label, value, placeholder, onChange, onCommit, actions, children }: {
  title: string;
  /** The box's accessible name, when the title alone does not say enough. */
  label?: string;
  value: string;
  placeholder: string;
  onChange: (next: string) => void;
  /** Leaving the box. */
  onCommit?: () => void;
  actions?: ReactNode;
  /** Shown between the heading and the text: a confirmation, an error. */
  children?: ReactNode;
}) {
  const { t } = useI18n();
  const [editing, setEditing] = useState(false);
  const [unfolded, setUnfolded] = useState(false);
  const box = useRef<HTMLTextAreaElement>(null);
  const wantsFocus = useRef(false);
  const empty = value.trim() === "";
  const folds = value.length > FOLD_OVER;

  useEffect(() => {
    if (!editing || !wantsFocus.current) return;
    wantsFocus.current = false;
    box.current?.focus();
  }, [editing]);

  const edit = () => {
    wantsFocus.current = true;
    setEditing(true);
  };

  return (
    <div className="sec prose-field">
      <h4>
        <span>{title}</span>
        <span className="sec-actions">
          {actions}
          {!editing && !empty && (
            <button type="button" aria-label={t("proseField.editNamed", { name: label ?? title })} onClick={edit}>
              <Pencil size={11} /> {t("proseField.edit")}
            </button>
          )}
        </span>
      </h4>
      {children}
      {editing || empty ? (
        <textarea
          ref={box}
          rows={2}
          className="prose-field-edit"
          aria-label={label ?? title}
          placeholder={placeholder}
          value={value}
          onFocus={() => setEditing(true)}
          onChange={(e) => onChange(e.target.value)}
          onBlur={() => {
            setEditing(false);
            onCommit?.();
          }}
        />
      ) : (
        <>
          <div
            className={`prose-field-read${folds && !unfolded ? " is-folded" : ""}`}
            // A shortcut for the mouse; the Edit button is the accessible way in.
            onClick={(e) => {
              if ((e.target as HTMLElement).closest("a, summary")) return;
              if (window.getSelection()?.toString()) return;
              edit();
            }}
          >
            <Markdown text={toReadable(value)} />
          </div>
          {folds && (
            <button type="button" className="prose-field-more" aria-expanded={unfolded} onClick={() => setUnfolded((v) => !v)}>
              {unfolded ? t("proseField.less") : t("proseField.more")}
            </button>
          )}
        </>
      )}
    </div>
  );
}

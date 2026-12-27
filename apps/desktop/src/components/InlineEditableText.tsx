import { useCallback, useEffect, useRef, useState, type ChangeEvent, type KeyboardEvent } from "react";

interface Props {
  value: string;
  ariaLabel: string;
  className?: string;
  autoFocus?: boolean;
  allowEmpty?: boolean;
  placeholder?: string;
  readOnly?: boolean;
  /** Wraps and grows with the text instead of cutting it off at one line. */
  wrap?: boolean;
  onCommit: (value: string) => void | Promise<void>;
  onCancel?: () => void;
}

export function InlineEditableText({ value, ariaLabel, className, autoFocus, allowEmpty = false, placeholder, readOnly, wrap = false, onCommit, onCancel }: Props) {
  const [draft, setDraft] = useState(value);
  const inputRef = useRef<HTMLInputElement & HTMLTextAreaElement>(null);
  const committingRef = useRef(false);
  const cancelingRef = useRef(false);

  useEffect(() => {
    setDraft(value);
  }, [value]);

  useEffect(() => {
    if (!autoFocus) return;
    inputRef.current?.focus();
    inputRef.current?.select();
  }, [autoFocus]);

  const commit = useCallback(async () => {
    if (cancelingRef.current) {
      cancelingRef.current = false;
      return;
    }
    if (committingRef.current) return;
    const next = draft.trim();
    if ((!allowEmpty && !next) || next === value) {
      setDraft(value);
      return;
    }
    committingRef.current = true;
    try {
      await onCommit(next);
      setDraft(next);
    } catch {
      setDraft(value);
    } finally {
      committingRef.current = false;
    }
  }, [allowEmpty, draft, onCommit, value]);

  const field = {
    ref: inputRef,
    "aria-label": ariaLabel,
    className: `inline-edit-input${className ? ` ${className}` : ""}`,
    value: draft,
    placeholder,
    readOnly,
    // A title is one line of text however many rows it takes.
    onChange: (e: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => setDraft(e.target.value.replace(/[\r\n]+/g, " ")),
    onBlur: () => { void commit(); },
    onKeyDown: (e: KeyboardEvent<HTMLInputElement | HTMLTextAreaElement>) => {
      if (e.key === "Enter") {
        e.preventDefault();
        void commit();
        e.currentTarget.blur();
      } else if (e.key === "Escape") {
        e.preventDefault();
        cancelingRef.current = true;
        setDraft(value);
        onCancel?.();
        e.currentTarget.blur();
      }
    },
  };
  if (!wrap) return <input {...field} />;
  return (
    <span className="inline-edit-grow" data-value={draft || placeholder}>
      <textarea rows={1} {...field} />
    </span>
  );
}

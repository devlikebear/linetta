import { useEffect, useRef, useState, type ReactNode } from "react";
import { MoreHorizontal } from "../lib/icons";
import { useI18n } from "../lib/i18n";
import "./MoreMenu.css";

/** The ⋯ of a panel: what is needed now and then, out of the way until then.
 *  `children` is mounted only while the menu is open. */
export function MoreMenu({ children }: Readonly<{ children: (close: () => void) => ReactNode }>) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!open) return;
    // Captured: the panels stop mousedown from reaching the document.
    const outside = (e: MouseEvent) => { if (!root.current?.contains(e.target as Node)) setOpen(false); };
    document.addEventListener("mousedown", outside, true);
    return () => document.removeEventListener("mousedown", outside, true);
  }, [open]);
  return (
    <div
      className="more-menu"
      ref={root}
      onKeyDown={(e) => {
        if (e.key !== "Escape" || !open) return;
        e.stopPropagation();
        setOpen(false);
        trigger.current?.focus();
      }}
    >
      <button ref={trigger} type="button" className="panel-close" aria-label={t("common.more")} title={t("common.more")} aria-expanded={open} onClick={() => setOpen(!open)}>
        <MoreHorizontal size={16} />
      </button>
      {open && <div className="more-menu-pop">{children(() => setOpen(false))}</div>}
    </div>
  );
}

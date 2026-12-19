import { useRef, type KeyboardEvent, type PointerEvent } from "react";
import type { PaneSize } from "../hooks/usePaneWidths";
import "./PaneResizer.css";

const KEY_STEP = 16;

/**
 * The draggable edge between the editor and a side pane. A drag writes the
 * width straight to the layout's CSS variable and commits it once on release,
 * so the editor is not re-rendered for every pixel. Arrow keys move it too,
 * and a double click goes back to the default width.
 */
export function PaneResizer({ side, size, label, title }: {
  side: "rail" | "right";
  size: PaneSize;
  label: string;
  title: string;
}) {
  const drag = useRef<{ x: number; from: number; width?: number } | null>(null);
  // Toward the editor makes the pane wider: rightward for the rail.
  const direction = side === "rail" ? 1 : -1;

  const draw = (el: HTMLElement, width: number) => {
    el.parentElement?.style.setProperty(`--${side}-user`, `${width}px`);
    el.setAttribute("aria-valuenow", String(width));
  };

  const onPointerDown = (e: PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    // Keeps the editor's selection and focus where they are.
    e.preventDefault();
    e.currentTarget.setPointerCapture?.(e.pointerId);
    e.currentTarget.classList.add("is-dragging");
    drag.current = { x: e.clientX, from: size.width };
  };
  const onPointerMove = (e: PointerEvent<HTMLDivElement>) => {
    if (!drag.current) return;
    drag.current.width = size.clamp(drag.current.from + (e.clientX - drag.current.x) * direction);
    draw(e.currentTarget, drag.current.width);
  };
  const onDragEnd = (e: PointerEvent<HTMLDivElement>) => {
    const ended = drag.current;
    drag.current = null;
    e.currentTarget.classList.remove("is-dragging");
    // A click that moved nothing must not pin the default width.
    if (ended?.width !== undefined) size.commit(ended.width);
  };
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    let next: number;
    if (e.key === "ArrowRight") next = size.width + KEY_STEP * direction;
    else if (e.key === "ArrowLeft") next = size.width - KEY_STEP * direction;
    else if (e.key === "Home") next = size.min;
    else if (e.key === "End") next = size.max;
    else return;
    e.preventDefault();
    size.commit(size.clamp(next));
  };

  return (
    <div
      className={`pane-resizer is-${side}`}
      role="separator"
      aria-orientation="vertical"
      aria-label={label}
      aria-valuenow={size.width}
      aria-valuemin={size.min}
      aria-valuemax={size.max}
      tabIndex={0}
      title={title}
      data-testid={`pane-resizer-${side}`}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={onDragEnd}
      onPointerCancel={onDragEnd}
      onDoubleClick={() => size.commit(undefined)}
      onKeyDown={onKeyDown}
    />
  );
}

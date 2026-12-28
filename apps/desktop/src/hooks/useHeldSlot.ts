import { useEffect, useReducer, useRef, type MutableRefObject } from "react";

/** Holds the right-hand slot on a panel with unsaved writing in it.
 *
 *  Many things can take the slot — the toolbar, a command, a mention click, an
 *  agent opening its own panel — so the question is not asked at each of them.
 *  When `wanted` would show another panel while `dirtyRef` is set, this keeps
 *  answering with the panel on screen, asks once, and then either lets the
 *  wanted one through or hands the old state back to `restore`.
 *
 *  `keyOf` names what is on screen: two states with one key show the same. */
export function useHeldSlot<S>(
  wanted: S,
  keyOf: (slot: S) => string,
  dirtyRef: MutableRefObject<boolean>,
  ask: () => Promise<boolean>,
  restore: (slot: S) => void,
): S {
  const shown = useRef(wanted);
  const latest = useRef(wanted);
  const asking = useRef(false);
  const [, rerender] = useReducer((n: number) => n + 1, 0);
  const held = dirtyRef.current && keyOf(wanted) !== keyOf(shown.current);

  useEffect(() => {
    latest.current = wanted;
    if (!dirtyRef.current || keyOf(wanted) === keyOf(shown.current)) {
      shown.current = wanted;
      return;
    }
    if (asking.current) return;
    asking.current = true;
    void ask().then((discard) => {
      asking.current = false;
      if (discard) {
        dirtyRef.current = false;
        shown.current = latest.current;
        rerender();
      } else {
        restore(shown.current);
      }
    });
  });

  return held ? shown.current : wanted;
}

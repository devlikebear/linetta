import { act, renderHook } from "@testing-library/react";
import { useRef, useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { useHeldSlot } from "./useHeldSlot";

function setup() {
  let answer: (discard: boolean) => void = () => {};
  const ask = vi.fn(() => new Promise<boolean>((resolve) => { answer = resolve; }));
  const hook = renderHook(() => {
    const [slot, setSlot] = useState({ panel: "sheet", note: 0 });
    const dirty = useRef(false);
    const shown = useHeldSlot(slot, (s) => s.panel, dirty, ask, setSlot);
    return { slot, setSlot, dirty, shown };
  });
  return { hook, ask, answer: async (v: boolean) => { await act(async () => answer(v)); } };
}

describe("useHeldSlot", () => {
  it("lets a panel go without asking when nothing is unsaved", () => {
    const { hook, ask } = setup();
    act(() => hook.result.current.setSlot({ panel: "agent", note: 0 }));
    expect(hook.result.current.shown.panel).toBe("agent");
    expect(ask).not.toHaveBeenCalled();
  });

  it("keeps the panel on screen while asking, and puts the state back when told to stay", async () => {
    const { hook, ask, answer } = setup();
    hook.result.current.dirty.current = true;
    act(() => hook.result.current.setSlot({ panel: "agent", note: 0 }));
    expect(hook.result.current.shown.panel).toBe("sheet");
    expect(ask).toHaveBeenCalledTimes(1);
    await answer(false);
    expect(hook.result.current.slot.panel).toBe("sheet");
    expect(hook.result.current.dirty.current).toBe(true);
    // And it asks again the next time.
    act(() => hook.result.current.setSlot({ panel: "facts", note: 0 }));
    expect(ask).toHaveBeenCalledTimes(2);
  });

  it("asks once however often the target moves, and goes to the last one", async () => {
    const { hook, ask, answer } = setup();
    hook.result.current.dirty.current = true;
    act(() => hook.result.current.setSlot({ panel: "agent", note: 0 }));
    act(() => hook.result.current.setSlot({ panel: "facts", note: 0 }));
    expect(ask).toHaveBeenCalledTimes(1);
    await answer(true);
    expect(hook.result.current.shown.panel).toBe("facts");
    expect(hook.result.current.dirty.current).toBe(false);
  });

  it("follows changes that keep the same panel on screen", () => {
    const { hook, ask } = setup();
    hook.result.current.dirty.current = true;
    act(() => hook.result.current.setSlot({ panel: "sheet", note: 2 }));
    expect(hook.result.current.shown.note).toBe(2);
    expect(ask).not.toHaveBeenCalled();
  });
});

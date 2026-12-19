/** How much of the writing area the side pane takes; remembered on this device. */
export const DEFAULT_SIDE_SHARE = 0.5;
const KEY = "linetta.sidePane.share";

export function clampSideShare(share: number): number {
  return Math.min(0.7, Math.max(0.25, share));
}

export function readSideShare(): number {
  try {
    const raw = window.localStorage.getItem(KEY);
    const share = raw === null ? NaN : Number(raw);
    return Number.isFinite(share) ? clampSideShare(share) : DEFAULT_SIDE_SHARE;
  } catch {
    return DEFAULT_SIDE_SHARE;
  }
}

export function saveSideShare(share: number) {
  try {
    window.localStorage.setItem(KEY, String(share));
  } catch {
    // Remembering the width is a convenience.
  }
}

import { Fragment, type Node as PMNode } from "@tiptap/pm/model";
import { paragraphRanges } from "./paragraphRanges";
import type { DiffBlock } from "./textDiff";

export type Change = Extract<DiffBlock, { kind: "change" }>;
export type ImpactTarget = { key: string; since: number };
export type FindImpact = (kind: "ledger" | "fact", id: string) => void;

// Numbered prose excludes blanks and illustrations. Replace only the blocks
// that own the cited paragraphs, leaving unnumbered siblings in place.
function positions(doc: PMNode, expected: string[]) {
  const ranges = paragraphRanges(doc);
  if (ranges.length !== expected.length || ranges.some((r, i) => r.text !== expected[i])) return null;
  return ranges.map(r => doc.resolve(r.from).index(0));
}

function simpleBlock(doc: PMNode, indexes: number[], i: number) {
  const index = indexes[i];
  return index != null && indexes[i - 1] !== index && indexes[i + 1] !== index &&
    doc.child(index).isTextblock;
}

export function revertBlock(current: PMNode, original: PMNode, before: string[], after: string[], change: Change) {
  const old = positions(original, before);
  const now = positions(current, after);
  if (!old || !now || change.before.some(p => !simpleBlock(original, old, p.n - 1)) ||
      change.after.some(p => !simpleBlock(current, now, p.n - 1))) return null;
  const replacements = change.before.map(p => original.child(old[p.n - 1]));
  const children: PMNode[] = [];
  current.forEach(child => children.push(child));
  const start = change.at - 1;
  if (!change.after.length) {
    // Never split a list or a blockquote to restore a deleted paragraph.
    if (start > 0 && now[start] === now[start - 1]) return null;
    if (!now.length && current.eq(current.type.createAndFill()!)) children.length = 0;
    children.splice(now[start] ?? children.length, 0, ...replacements);
  } else {
    for (let i = change.after.length - 1; i >= 0; i--) {
      const end = i === change.after.length - 1 ? replacements.length : i + 1;
      children.splice(now[start + i], 1, ...replacements.slice(i, end));
    }
  }
  if (!children.length) return current.type.createAndFill();
  const fragment = Fragment.fromArray(children);
  return current.type.validContent(fragment) ? current.copy(fragment) : null;
}

export function weekday(day: number, first: string, locale: string) {
  if (!/^[0-6]$/.test(first) || !Number.isSafeInteger(day)) return "";
  // 2023-01-01 was Sunday. UTC keeps the fictional clock independent of DST.
  return new Intl.DateTimeFormat(locale, { weekday: "short", timeZone: "UTC" })
    .format(Date.UTC(2023, 0, Number(first) + (day % 7)));
}

export function idleBackup(run: () => Promise<void>) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let pending = false;
  let tail = Promise.resolve();
  function flush() {
    clearTimeout(timer);
    if (pending) {
      pending = false;
      tail = tail.then(run, run);
    }
    return tail;
  }
  return {
    touch() {
      pending = true;
      clearTimeout(timer);
      timer = setTimeout(() => void flush(), 30_000);
    },
    flush,
  };
}

export function parkSidePane(inspector: boolean, wide: boolean) {
  return inspector && !wide;
}

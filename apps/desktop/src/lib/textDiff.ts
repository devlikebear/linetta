/** A before/after comparison of a scene, by paragraph and, inside a changed
 *  paragraph, by word (어절). */

export interface DiffSegment {
  text: string;
  /** Not on the other side. Never set in a paragraph that was rewritten
   *  whole, where marking nearly every word would only be noise. */
  changed: boolean;
}

export interface DiffParagraph {
  /** 1-based number in its own side's text, as the agent cites it. */
  n: number;
  segments: DiffSegment[];
}

export type DiffBlock =
  | { kind: "same"; paragraphs: { n: number; text: string }[] }
  | {
      kind: "change";
      before: DiffParagraph[];
      after: DiffParagraph[];
      /** The paragraph of the new text the change sits at: its first new
       *  paragraph, or for a deletion the one that closed the gap. */
      at: number;
    };

/** Cells in a comparison table beyond which the detail is not worth the wait. */
const MAX_CELLS = 4_000_000;
/** Below this share of common text a paragraph counts as rewritten. */
const MIN_SHARED = 0.25;

/** Index pairs of a longest common subsequence, or null when it is too big. */
function commonPairs(a: readonly string[], b: readonly string[]): [number, number][] | null {
  let start = 0;
  while (start < a.length && start < b.length && a[start] === b[start]) start++;
  let endA = a.length;
  let endB = b.length;
  while (endA > start && endB > start && a[endA - 1] === b[endB - 1]) {
    endA--;
    endB--;
  }
  const rows = endA - start;
  const cols = endB - start;
  if (rows * cols > MAX_CELLS) return null;

  const width = cols + 1;
  const table = new Uint32Array((rows + 1) * width);
  for (let i = rows - 1; i >= 0; i--) {
    for (let j = cols - 1; j >= 0; j--) {
      table[i * width + j] = a[start + i] === b[start + j]
        ? table[(i + 1) * width + j + 1] + 1
        : Math.max(table[(i + 1) * width + j], table[i * width + j + 1]);
    }
  }

  const pairs: [number, number][] = [];
  for (let i = 0; i < start; i++) pairs.push([i, i]);
  let i = 0;
  let j = 0;
  while (i < rows && j < cols) {
    if (a[start + i] === b[start + j]) {
      pairs.push([start + i, start + j]);
      i++;
      j++;
    } else if (table[(i + 1) * width + j] >= table[i * width + j + 1]) {
      i++;
    } else {
      j++;
    }
  }
  for (let k = 0; k < a.length - endA; k++) pairs.push([endA + k, endB + k]);
  return pairs;
}

interface Word {
  paragraph: number;
  text: string;
  key: string;
}

function wordsOf(paragraphs: readonly string[]): Word[] {
  return paragraphs.flatMap((text, paragraph) =>
    (text.match(/\s*\S+\s*/g) ?? []).map((word) => ({ paragraph, text: word, key: word.trim() })),
  );
}

function plain(paragraphs: readonly string[], from: number): DiffParagraph[] {
  return paragraphs.map((text, i) => ({ n: from + i + 1, segments: [{ text, changed: false }] }));
}

function marked(words: readonly Word[], kept: ReadonlySet<number>, first: number, last: number, from: number): DiffParagraph[] {
  const out: DiffParagraph[] = [];
  for (let p = first; p <= last; p++) out.push({ n: from + p + 1, segments: [] });
  words.forEach((word, i) => {
    if (word.paragraph < first || word.paragraph > last) return;
    const { segments } = out[word.paragraph - first];
    const changed = !kept.has(i);
    const previous = segments[segments.length - 1];
    if (previous && previous.changed === changed) previous.text += word.text;
    else segments.push({ text: word.text, changed });
  });
  return out;
}

const sizeOf = (words: readonly Word[]) => words.reduce((sum, w) => sum + w.key.length, 0);

/** Splits a run of changed paragraphs into one change per paragraph that can
 *  be recognised on both sides (or per split or merged group of them), so a
 *  scene polished from end to end does not come back as one block of all the
 *  old text above all the new. */
function changeBlocks(before: readonly string[], after: readonly string[], i: number, j: number): DiffBlock[] {
  const out: DiffBlock[] = [];
  // Paragraph ranges of this run, [from, to).
  const whole = (fromP: number, toP: number, fromQ: number, toQ: number) => {
    if (fromP === toP && fromQ === toQ) return;
    out.push({
      kind: "change",
      before: plain(before.slice(fromP, toP), i + fromP),
      after: plain(after.slice(fromQ, toQ), j + fromQ),
      at: j + fromQ + 1,
    });
  };

  const left = wordsOf(before);
  const right = wordsOf(after);
  const pairs = commonPairs(left.map((w) => w.key), right.map((w) => w.key)) ?? [];
  const leftSize = before.map((_, p) => sizeOf(left.filter((w) => w.paragraph === p)));
  const rightSize = after.map((_, q) => sizeOf(right.filter((w) => w.paragraph === q)));

  // How much text each pair of paragraphs shares, in reading order.
  const links: { p: number; q: number; shared: number; pairs: [number, number][] }[] = [];
  for (const pair of pairs) {
    const p = left[pair[0]].paragraph;
    const q = right[pair[1]].paragraph;
    let last = links[links.length - 1];
    if (last?.p !== p || last.q !== q) links.push(last = { p, q, shared: 0, pairs: [] });
    last.shared += left[pair[0]].key.length;
    last.pairs.push(pair);
  }

  let doneP = 0;
  let doneQ = 0;
  let group: { p0: number; p1: number; q0: number; q1: number; pairs: [number, number][] } | null = null;
  const closeGroup = () => {
    if (!group) return;
    const { p0, p1, q0, q1 } = group;
    whole(doneP, p0, doneQ, q0);
    const keptLeft = new Set(group.pairs.map(([l]) => l));
    const keptRight = new Set(group.pairs.map(([, r]) => r));
    out.push({
      kind: "change",
      before: marked(left, keptLeft, p0, p1, i),
      after: marked(right, keptRight, q0, q1, j),
      at: j + q0 + 1,
    });
    doneP = p1 + 1;
    doneQ = q1 + 1;
    group = null;
  };
  for (const link of links) {
    // Measured against the shorter side, so half of a paragraph split in two
    // still counts as that paragraph.
    if (link.shared < MIN_SHARED * Math.min(leftSize[link.p], rightSize[link.q])) continue;
    const open = group as { p0: number; p1: number; q0: number; q1: number; pairs: [number, number][] } | null;
    if (open && (link.p <= open.p1 || link.q <= open.q1)) {
      open.p1 = link.p;
      open.q1 = link.q;
      open.pairs.push(...link.pairs);
    } else {
      closeGroup();
      group = { p0: link.p, p1: link.p, q0: link.q, q1: link.q, pairs: [...link.pairs] };
    }
  }
  closeGroup();
  whole(doneP, before.length, doneQ, after.length);
  return out;
}

/** Compares two versions of a scene given as numbered paragraphs. */
export function diffParagraphs(before: readonly string[], after: readonly string[]): DiffBlock[] {
  const blocks: DiffBlock[] = [];
  const pairs = commonPairs(before, after) ?? [];
  let i = 0;
  let j = 0;
  for (const [nextI, nextJ] of [...pairs, [before.length, after.length] as [number, number]]) {
    if (nextI > i || nextJ > j) blocks.push(...changeBlocks(before.slice(i, nextI), after.slice(j, nextJ), i, j));
    if (nextI < before.length && nextJ < after.length) {
      const last = blocks[blocks.length - 1];
      const paragraph = { n: nextJ + 1, text: after[nextJ] };
      if (last?.kind === "same") last.paragraphs.push(paragraph);
      else blocks.push({ kind: "same", paragraphs: [paragraph] });
    }
    i = nextI + 1;
    j = nextJ + 1;
  }
  return blocks;
}

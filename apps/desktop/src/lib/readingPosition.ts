/**
 * Where the writer was in each scene: the cursor and what was on screen. Kept
 * on this device so a scene opens where it was left, and so an agent's edit,
 * which remounts the editor on a new doc, does not lose the place.
 *
 * Places are described by paragraph rather than by document position: an edit
 * above the place moves every position below it. A paragraph is recognized by
 * a hash of its text, so no prose is copied out of the library.
 */
import type { Node as ProseMirrorNode } from "@tiptap/pm/model";

const KEY = "linetta.readingPosition.v1";
/** Scenes remembered; the ones left longest ago are dropped first. */
const MAX_SCENES = 200;
/** Paragraphs recorded on each side of the cursor's. */
const CURSOR_NEIGHBORS = 2;

export interface TextBlock {
  /** Position of the first character inside the block. */
  start: number;
  /** Size of the block's content. */
  size: number;
  /** 0 for a blank block, which identifies nothing. */
  hash: number;
}

export interface BlockAnchor {
  index: number;
  hash: number;
}

/** A line on screen: `offset` into its paragraph, `y` px below the scroller's top. */
export interface LineAnchor extends BlockAnchor {
  offset: number;
  y: number;
}

export interface CursorPlace {
  index: number;
  offset: number;
  around: BlockAnchor[];
}

export interface ReadingPosition {
  cursor: CursorPlace;
  /** Lines on screen from the top down; "top" when nothing was scrolled. */
  view: "top" | LineAnchor[];
}

export function textBlocks(doc: ProseMirrorNode): TextBlock[] {
  const blocks: TextBlock[] = [];
  doc.descendants((node, pos) => {
    if (!node.isTextblock) return true;
    blocks.push({ start: pos + 1, size: node.content.size, hash: hashText(node.textContent) });
    return false;
  });
  return blocks;
}

// FNV-1a. A collision only costs a slightly wrong place.
function hashText(text: string): number {
  const trimmed = text.trim();
  if (!trimmed) return 0;
  let hash = 0x811c9dc5;
  for (let i = 0; i < trimmed.length; i++) {
    hash = Math.imul(hash ^ trimmed.charCodeAt(i), 0x01000193);
  }
  return hash >>> 0 || 1;
}

/** How far the anchored paragraphs have moved: the shift most of them agree
 *  on, so one repeated line ("……") cannot pull the place elsewhere. */
export function findShift(blocks: TextBlock[], anchors: BlockAnchor[]): number {
  const votes = new Map<number, number>();
  for (const anchor of anchors) {
    if (!anchor.hash) continue;
    blocks.forEach((block, i) => {
      if (block.hash === anchor.hash) votes.set(i - anchor.index, (votes.get(i - anchor.index) ?? 0) + 1);
    });
  }
  let best = 0;
  let bestVotes = 0;
  for (const [shift, count] of votes) {
    if (count > bestVotes || (count === bestVotes && Math.abs(shift) < Math.abs(best))) {
      best = shift;
      bestVotes = count;
    }
  }
  return best;
}

export function describeCursor(blocks: TextBlock[], pos: number): CursorPlace {
  let index = 0;
  while (index + 1 < blocks.length && blocks[index + 1].start <= pos) index++;
  const block = blocks[index];
  const from = Math.max(0, index - CURSOR_NEIGHBORS);
  return {
    index,
    offset: block ? clamp(pos - block.start, 0, block.size) : 0,
    around: blocks
      .slice(from, index + CURSOR_NEIGHBORS + 1)
      .map(({ hash }, i) => ({ index: from + i, hash })),
  };
}

/** The document position for a remembered cursor, or null in a doc without text blocks. */
export function resolveCursor(blocks: TextBlock[], cursor: CursorPlace): number | null {
  if (blocks.length === 0) return null;
  const block = blocks[clamp(cursor.index + findShift(blocks, cursor.around), 0, blocks.length - 1)];
  return block.start + clamp(cursor.offset, 0, block.size);
}

/** The first remembered line whose paragraph is still there, and where it was
 *  on screen; when all of them were rewritten, the same paragraph number. */
export function resolveLine(blocks: TextBlock[], lines: LineAnchor[]): { pos: number; y: number } | null {
  if (blocks.length === 0 || lines.length === 0) return null;
  const shift = findShift(blocks, lines);
  const line = lines.find((l) => l.hash !== 0 && blocks[l.index + shift]?.hash === l.hash) ?? lines[0];
  const block = blocks[clamp(line.index + shift, 0, blocks.length - 1)];
  return { pos: block.start + clamp(line.offset, 0, block.size), y: line.y };
}

function clamp(n: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, n));
}

// Pairs, oldest first: an object would reorder number-like ids.
function readAll(): Array<[string, ReadingPosition]> {
  try {
    const parsed: unknown = JSON.parse(window.localStorage.getItem(KEY) ?? "[]");
    return Array.isArray(parsed) ? parsed.filter(isEntry) : [];
  } catch {
    return [];
  }
}

function isEntry(entry: unknown): entry is [string, ReadingPosition] {
  if (!Array.isArray(entry) || typeof entry[0] !== "string") return false;
  const position = entry[1] as Partial<ReadingPosition> | null;
  return Array.isArray(position?.cursor?.around) && (position.view === "top" || Array.isArray(position.view));
}

export function readReadingPosition(sceneId: string): ReadingPosition | null {
  return readAll().find(([id]) => id === sceneId)?.[1] ?? null;
}

export function saveReadingPosition(sceneId: string, position: ReadingPosition) {
  try {
    const others = readAll().filter(([id]) => id !== sceneId);
    window.localStorage.setItem(KEY, JSON.stringify([...others, [sceneId, position]].slice(-MAX_SCENES)));
  } catch {
    // Remembering the place is a convenience.
  }
}

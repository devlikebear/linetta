import {
  normalizedText,
  normalizeQuote,
  type NormalizedText,
  type ParagraphRange,
  type PassageMatch,
} from "./paragraphRanges";
import type { NotePosition } from "./types";

// A note is kept outside the scene's document and finds its passage by the
// words it quotes, so it survives an agent replacing the whole document.

/** The longest passage a note can hold; note.MaxQuoteRunes in the engine. */
export const MAX_NOTE_QUOTE = 1000;
const PREFIX_LENGTH = 40;
/** Below this a quote can turn up anywhere by chance. */
const SHORT_QUOTE = 10;
const SHORT_QUOTE_CONTEXT = 4;

/** A passage picked for a note, and where it is on screen. */
export interface NoteAt {
  position: NotePosition;
  rect: DOMRect;
}

/** A scene's text prepared once for looking up many notes. */
export interface NoteText {
  ranges: ParagraphRange[];
  all: NormalizedText;
}

export function noteText(ranges: ParagraphRange[]): NoteText {
  return { ranges, all: normalizedText(ranges, 1, ranges.length) };
}

function paragraphAt(ranges: ParagraphRange[], pos: number): number {
  let n = 0;
  for (const range of ranges) {
    if (range.from > pos) break;
    n = range.n;
  }
  return Math.max(1, n);
}

/** Describes document positions [from, to), or null when no text is there. */
export function describeNotePosition(text: NoteText, from: number, to: number): NotePosition | null {
  const { starts, ends } = text.all;
  let lo = 0;
  while (lo < starts.length && ends[lo] <= from) lo++;
  let hi = lo;
  while (hi < starts.length && starts[hi] < to) hi++;
  while (lo < hi && text.all.text[lo] === " ") lo++;
  while (hi > lo && text.all.text[hi - 1] === " ") hi--;
  if (lo >= hi) return null;
  return {
    quote: text.all.text.slice(lo, hi),
    prefix: text.all.text.slice(Math.max(0, lo - PREFIX_LENGTH), lo).trim(),
    paragraph: paragraphAt(text.ranges, starts[lo]),
  };
}

function commonEnd(a: string, b: string): number {
  let n = 0;
  while (n < a.length && n < b.length && a[a.length - 1 - n] === b[b.length - 1 - n]) n++;
  return n;
}

/** Finds a note's passage. Where the words repeat, the one with the same text
 *  before it wins, then the one nearest the paragraph it was in. */
export function findNotePosition(text: NoteText, note: NotePosition): PassageMatch | null {
  const quote = normalizeQuote(note.quote);
  if (!quote) return null;
  const prefix = normalizeQuote(note.prefix);
  const { starts, ends } = text.all;
  let best: { at: number; context: number; away: number } | null = null;
  let count = 0;
  for (let at = text.all.text.indexOf(quote); at >= 0; at = text.all.text.indexOf(quote, at + 1)) {
    count++;
    const before = text.all.text.slice(Math.max(0, at - PREFIX_LENGTH - 1), at).trimEnd();
    const context = commonEnd(before, prefix);
    const away = Math.abs(paragraphAt(text.ranges, starts[at]) - note.paragraph);
    if (!best || context > best.context || (context === best.context && away < best.away)) best = { at, context, away };
  }
  if (!best) return null;
  // "그" is in every scene: a short quote needs its surroundings, too.
  if (
    quote.length < SHORT_QUOTE
    && best.context < Math.min(SHORT_QUOTE_CONTEXT, prefix.length)
    && !(count === 1 && best.away === 0)
  ) return null;
  return { from: starts[best.at], to: ends[best.at + quote.length - 1] };
}

const SENTENCE = /[^.!?…。！？\n]*[.!?…。！？]+["'”’」』)]*|[^.!?…。！？\n]+/g;

/** The sentence at a document position: what a note made at a bare cursor is
 *  about. Null on an empty line. */
export function sentenceAt(ranges: ParagraphRange[], pos: number): PassageMatch | null {
  const para = ranges.find((r) => pos >= r.from && pos <= r.to);
  if (!para) return null;
  let found: PassageMatch | null = null;
  for (const match of para.text.matchAll(SENTENCE)) {
    const lead = match[0].length - match[0].trimStart().length;
    const length = match[0].trim().length;
    if (length === 0) continue;
    const at = match.index + lead;
    found = { from: para.starts[at], to: para.ends[at + length - 1] };
    if (pos <= found.to) break;
  }
  return found;
}

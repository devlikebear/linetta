/**
 * Lays a plain-text plan, overview or synopsis out for reading. Writers and
 * agents often leave these as one unbroken paragraph. Nothing is stored: the
 * result is markdown for the reading view only, and editing shows the text
 * exactly as it was written.
 */

/** A paragraph longer than this is shown a sentence at a time. */
const LONG_PARAGRAPH = 160;

/** Lines that are already markdown are left as they are. */
const MARKDOWN_LINE = /^\s*(?:#{1,6}\s|[-*+]\s|\d{1,3}[.)]\s|>|\||```|~~~|---|<)/;

const TERMINATOR = /[.!?…。！？]/;
const CLOSER = /["'”’」』)\]）》〉]/;
const OPEN = "([（「『《〈“‘";
const CLOSE = ")]）」』》〉”’";

/** Splits at sentence ends outside brackets and quotes. A full stop after a
 *  digit or a Latin letter (1.5, A.) is not taken for one. */
export function splitSentences(text: string): string[] {
  const out: string[] = [];
  let depth = 0;
  let start = 0;
  for (let i = 0; i < text.length; i += 1) {
    const ch = text[i];
    if (OPEN.includes(ch)) depth += 1;
    else if (CLOSE.includes(ch)) depth = Math.max(0, depth - 1);
    if (!TERMINATOR.test(ch) || depth > 0) continue;
    if (ch === "." && /[0-9A-Za-z]/.test(text[i - 1] ?? "") && /[0-9A-Za-z]/.test(text.slice(i + 1).trimStart()[0] ?? "")) continue;
    let end = i + 1;
    while (end < text.length && (TERMINATOR.test(text[end]) || CLOSER.test(text[end]))) end += 1;
    // Latin and Korean put a space after a sentence; Japanese does not.
    if (end < text.length && !/\s/.test(text[end]) && !/[。！？]/.test(ch)) continue;
    out.push(text.slice(start, end).trim());
    start = end;
    i = end - 1;
  }
  const rest = text.slice(start).trim();
  if (rest) out.push(rest);
  return out.filter(Boolean);
}

/** Sets a leading [tag] or a short "label:" in bold. */
function emphasizeLabel(line: string): string {
  const tag = /^\[([^\][]{1,30})\](?!\()\s*/.exec(line);
  if (tag) return `**[${tag[1]}]** ${line.slice(tag[0].length)}`.trimEnd();
  const label = /^([^\s:：*_`[\]()]{1,10}(?: [^\s:：*_`[\]()]{1,8})?)[:：]\s+/.exec(line);
  if (label) return `**${label[1]}** ${line.slice(label[0].length)}`;
  return line;
}

export function toReadable(text: string): string {
  const out: string[] = [];
  let fenced = false;
  for (const raw of text.replace(/\r\n?/g, "\n").split("\n")) {
    if (/^\s*(?:```|~~~)/.test(raw)) fenced = !fenced;
    if (fenced || MARKDOWN_LINE.test(raw) || raw.trim() === "") {
      out.push(raw);
      continue;
    }
    const line = raw.trim();
    const parts = line.length > LONG_PARAGRAPH ? splitSentences(line) : [line];
    // A blank line each way: plain text's line breaks are breaks here too.
    if (out.length > 0 && out[out.length - 1].trim() !== "") out.push("");
    out.push(parts.map(emphasizeLabel).join("\n\n"), "");
  }
  return out.join("\n").trim();
}

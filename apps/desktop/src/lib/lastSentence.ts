interface DocNode {
  type?: string;
  text?: string;
  content?: DocNode[];
}

/** A line longer than this no longer reads as one sentence on the shelf. */
const MAX_LENGTH = 90;

function blocks(node: DocNode, out: string[]): void {
  const inline = node.content?.some((child) => typeof child.text === "string");
  if (inline) {
    // Mentions are inline nodes without text of their own; the prose reads on.
    out.push(node.content!.map((child) => child.text ?? mentionLabel(child)).join(""));
    return;
  }
  node.content?.forEach((child) => blocks(child, out));
}

function mentionLabel(node: DocNode): string {
  const attrs = (node as { attrs?: { label?: unknown } }).attrs;
  return typeof attrs?.label === "string" ? attrs.label : " ";
}

/** The last sentence of a scene's document, or "" when it holds no prose. */
export function lastSentence(contentDoc: string | undefined): string {
  if (!contentDoc) return "";
  let doc: DocNode;
  try {
    doc = JSON.parse(contentDoc) as DocNode;
  } catch {
    return "";
  }
  const lines: string[] = [];
  blocks(doc, lines);
  const last = lines.map((line) => line.replace(/\s+/g, " ").trim()).filter(Boolean).pop();
  if (!last) return "";
  // A closing quote belongs to the sentence before it.
  const sentences = last.match(/[^.!?。！？…]+(?:[.!?。！？…]+["'”’」』)]*|$)/g) ?? [last];
  const sentence = (sentences[sentences.length - 1] || last).trim() || last;
  const chars = Array.from(sentence);
  return chars.length > MAX_LENGTH ? `…${chars.slice(-MAX_LENGTH).join("").trimStart()}` : sentence;
}

import type { MessageKey } from "./i18n";
import type { Entity, EntityFieldValue, SuggestionItem } from "./types";

/** A suggested change to one field of one element. */
export type FieldChange = SuggestionItem & { before: EntityFieldValue };

export const isFieldChange = (item: SuggestionItem): item is FieldChange => item.before != null;

/** Names a field the same way whether it comes from a suggestion or a draft. */
export const fieldSlot = (field: EntityFieldValue["field"], key = "") => (field === "attribute" ? `attribute:${key}` : field);

export function fieldLabel(before: EntityFieldValue, t: (key: MessageKey) => string): string {
  if (before.field === "attribute") return before.key ?? "";
  return t(before.field === "role" ? "entity.role" : "entity.summary");
}

export function proposedValue({ op, before }: FieldChange): string {
  if (before.field === "attribute") return op.attributes?.[before.key ?? ""] ?? "";
  return (before.field === "role" ? op.role : op.summary) ?? "";
}

type Rows = { key: string; value: string }[];

/** Brings attribute rows being edited up to `next`, leaving alone every row
 *  the writer has changed since `old` was read. */
export function mergeAttributes(rows: Rows, old: Entity["attributes"], next: Entity["attributes"]): Rows {
  const out: Rows = [];
  const seen = new Set<string>();
  for (const row of rows) {
    const key = row.key.trim();
    seen.add(key);
    if (old[key] !== row.value) out.push(row);
    else if (key in next) out.push({ key, value: next[key] });
  }
  for (const [key, value] of Object.entries(next)) {
    // In `old` but in no row: the writer took it out.
    if (!seen.has(key) && !(key in old)) out.push({ key, value });
  }
  return out;
}

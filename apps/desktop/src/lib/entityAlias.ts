import type { Entity } from "./types";

/** The alias a search found the element by, when its name does not match: the
 *  writer typed one name and is shown another, so the row says why. */
export function matchedAlias(entity: Pick<Entity, "name" | "aliases">, query: string): string | undefined {
  const q = query.trim().toLowerCase();
  if (!q || entity.name.toLowerCase().includes(q)) return undefined;
  const hits = (entity.aliases ?? []).filter((alias) => alias.toLowerCase().includes(q));
  return hits.find((alias) => alias.toLowerCase() === q) ?? hits[0];
}

/** Aliases as typed in one field, separated by commas. */
export function parseAliases(text: string): string[] {
  return [...new Set(text.split(/[,，、\n]/).map((alias) => alias.trim()).filter(Boolean))];
}

/** Where the writer was when the app restarted into an update, kept across
 *  that one restart. */
export interface UpdateResume {
  path: string;
  from: string;
}

const KEY = "linetta.update.resume";

export function keepUpdateResume(resume: UpdateResume): void {
  try {
    localStorage.setItem(KEY, JSON.stringify(resume));
  } catch {
    // Without it the app opens on the library, as any launch does.
  }
}

/** Reads it once: the next launch is an ordinary one. */
export function takeUpdateResume(): UpdateResume | null {
  try {
    const raw = localStorage.getItem(KEY);
    localStorage.removeItem(KEY);
    if (!raw) return null;
    const value = JSON.parse(raw) as Partial<UpdateResume>;
    if (typeof value.from !== "string" || !value.path?.startsWith("/")) return null;
    return { path: value.path, from: value.from };
  } catch {
    return null;
  }
}

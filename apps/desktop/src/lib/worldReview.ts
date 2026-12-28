import type { ContinuityCheck, ContinuityObservation } from "./types";

/** An open setting contradiction: what "확인할 것" gathers. Opinions about the
 *  prose (readability, pacing, a motive) stay in the continuity record. */
export function isOpenContradiction(o: ContinuityObservation): boolean {
  return o.status === "open" && o.kind === "contradiction"
    && !["readability", "pacing", "motive"].includes(o.category as string);
}

export function countContradictions(checks: ContinuityCheck[]): number {
  return checks.reduce((n, c) => n + c.observations.filter(isOpenContradiction).length, 0);
}

import { useEffect, useState } from "react";

const read = (query: string) => typeof window !== "undefined" && Boolean(window.matchMedia?.(query).matches);

/** Whether the window matches `query` now. */
export function useMediaQuery(query: string): boolean {
  const [matches, setMatches] = useState(() => read(query));
  useEffect(() => {
    const media = window.matchMedia?.(query);
    if (!media) return;
    const update = () => setMatches(media.matches);
    media.addEventListener("change", update);
    update();
    return () => media.removeEventListener("change", update);
  }, [query]);
  return matches;
}

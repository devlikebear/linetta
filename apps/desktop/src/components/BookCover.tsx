import "./BookCover.css";

const COLORS = 6;

/** Which of the cover colours a work wears. It follows the id, so a work keeps
 *  its cover however the shelf is ordered. */
export function coverColor(id: string): number {
  let hash = 0;
  for (let i = 0; i < id.length; i++) hash = (hash * 31 + id.charCodeAt(i)) >>> 0;
  return (hash % COLORS) + 1;
}

/** A cover made from the title: its first letter, cropped large, over a solid
 *  band that keeps the title readable. */
export function BookCover({ id, title }: Readonly<{ id: string; title: string }>) {
  const first = Array.from(title.trim())[0] ?? "";
  return (
    <span className={`cover cover-${coverColor(id)}`}>
      <span className="cover-glyph" aria-hidden="true">{first}</span>
      <span className="cover-title">{title}</span>
    </span>
  );
}

/** Opens the work out of its cover: the cover grows over the window and fades
 *  while the workspace loads underneath. */
export function openFromCover(cover: Element | null, id: string) {
  if (!cover || typeof window.matchMedia !== "function") return;
  if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  const rect = cover.getBoundingClientRect();
  if (rect.width === 0) return;
  const sheet = document.createElement("div");
  sheet.className = `cover-fly cover-${coverColor(id)}`;
  sheet.setAttribute("aria-hidden", "true");
  sheet.style.setProperty("--x", `${rect.left}px`);
  sheet.style.setProperty("--y", `${rect.top}px`);
  sheet.style.setProperty("--sx", String(rect.width / window.innerWidth));
  sheet.style.setProperty("--sy", String(rect.height / window.innerHeight));
  const done = () => sheet.remove();
  sheet.addEventListener("animationend", done);
  window.setTimeout(done, 1200);
  document.body.appendChild(sheet);
}

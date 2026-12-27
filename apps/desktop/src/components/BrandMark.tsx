/** Linetta's mark: an L with the ribbon that keeps the writer's place. */
export function BrandMark({ size = 26 }: Readonly<{ size?: number }>) {
  return (
    <svg className="brand-mark" width={size} height={size} viewBox="0 0 34 34" aria-hidden="true">
      <path d="M8 5h6v18h13v6H8z" fill="currentColor" />
      <path d="M21 5h6v11l-3-2.5-3 2.5z" fill="var(--now)" />
    </svg>
  );
}

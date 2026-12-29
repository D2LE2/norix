/** Norix mark: three nodes on a mesh. */
export function NorixMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" className={className} aria-hidden fill="none">
      <path d="M6 17.5 12 6.5l6 11H6Z" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round" opacity="0.55" />
      <circle cx="12" cy="6.5" r="2.6" fill="currentColor" />
      <circle cx="6" cy="17.5" r="2.6" fill="currentColor" />
      <circle cx="18" cy="17.5" r="2.6" fill="currentColor" />
    </svg>
  )
}

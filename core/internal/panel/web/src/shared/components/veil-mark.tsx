/** The Veil "V" mark, drawn in the current text colour. */
export function VeilMark({ className }: { className?: string }) {
  return (
    <svg className={className} viewBox="4 6 40 38.4" aria-hidden="true">
      <path
        fill="currentColor"
        d="M17.32 36.4 14.83 30H36.17L33.68 36.4ZM18.93 44.4 16.44 38H31.56L29.07 44.4ZM44 6 41.51 12.4H30.6L33 6ZM4 6H15L17.4 12.4H6.49ZM42.89 14 40.4 20.4H29.6L32 14ZM11.6 20.4 9.11 14H20L22.4 20.4ZM36.78 22 34.29 28.4H23.6L26 22ZM11.71 28.4 9.22 22H20L22.4 28.4Z"
      />
    </svg>
  );
}

/** The 16px line icons of the row actions. */
const ICONS = {
  link: 'M2 2h4.5v4.5H2zM9.5 2H14v4.5H9.5zM2 9.5h4.5V14H2zM9.5 9.5h1.75v1.75H9.5zM12.25 12.25H14V14h-1.75zM12.25 9.5H14M9.5 13.9v-.9',
  edit: 'M10.6 2.9l2.5 2.5M2.5 13.5l.6-3.1 7.9-7.9a1.2 1.2 0 0 1 1.7 0l.8.8a1.2 1.2 0 0 1 0 1.7l-7.9 7.9z',
  remove: 'M2.5 4h11M6 4V2.5h4V4M4 4l.6 9.5h6.8L12 4M6.6 6.5v4.5M9.4 6.5v4.5',
  prompt: 'M3 4.5 6.5 8 3 11.5M8.5 12H13',
};

export type RowIcon = keyof typeof ICONS;

type Props = {
  icon: RowIcon;
  /** The tooltip: what the button does ("Remove"). */
  title: string;
  /** The accessible name, naming the row too ("Remove ams-1"). */
  label: string;
  disabled?: boolean;
  onClick: () => void;
};

/** A row action: an icon button with a tooltip and an accessible name. */
export function RowButton({ icon, title, label, disabled, onClick }: Props) {
  return (
    <button
      class="ib"
      type="button"
      title={title}
      aria-label={label}
      disabled={disabled}
      onClick={onClick}
    >
      <svg viewBox="0 0 16 16" aria-hidden="true">
        <path d={ICONS[icon]} />
      </svg>
    </button>
  );
}

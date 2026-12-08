import { useLocation } from 'preact-iso';

import { useLogout } from '../api/queries';
import { VeilMark } from './veil-mark';
import './top-bar.css';

const TABS = [
  { href: '/', label: 'Users', paths: ['/', '/users'] },
  { href: '/nodes', label: 'Nodes', paths: ['/nodes'] },
  { href: '/groups', label: 'Groups', paths: ['/groups'] },
] as const;

/** The bar above every signed-in page: brand, section tabs, this panel's host and Sign out. */
export function TopBar() {
  const { path } = useLocation();
  const logout = useLogout();

  return (
    <header class="top">
      <div class="top-in">
        <a class="brand" href="/" aria-label="Veil panel">
          <VeilMark class="brand-mark" />
          <span>Veil</span>
        </a>
        <nav class="tabs" aria-label="Sections">
          {TABS.map((tab) => (
            <a
              key={tab.href}
              href={tab.href}
              aria-current={tab.paths.some((p) => p === path) ? 'page' : undefined}
            >
              {tab.label}
            </a>
          ))}
        </nav>
        <span class="host">{location.host}</span>
        <button
          class="btn quiet signout"
          type="button"
          aria-label="Sign out"
          disabled={logout.isPending}
          onClick={() => logout.mutate()}
        >
          <svg viewBox="0 0 16 16" aria-hidden="true">
            <path d="M6.5 2.5h-4v11h4M10.5 5l3 3-3 3M13.5 8h-7" />
          </svg>
          <span>Sign out</span>
        </button>
      </div>
    </header>
  );
}

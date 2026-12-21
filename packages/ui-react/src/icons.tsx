import type { SVGProps } from 'react';

const SYMBOLS: { id: string; content: string }[] = [
  { id: 'i-menu', content: '<path d="M4 7h16M4 12h16M4 18h16"/>' },
  { id: 'i-search', content: '<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>' },
  { id: 'i-close', content: '<path d="m6 6 12 12M18 6 6 18"/>' },
  { id: 'i-inbox', content: '<path d="M4 13 6.5 5h11L20 13v6H4z"/><path d="M4 13h5l2 3h2l2-3h5"/>' },
  { id: 'i-bell', content: '<path d="M6 9a6 6 0 1 1 12 0c0 5 2 5 2 7H4c0-2 2-2 2-7ZM10 20a2 2 0 0 0 4 0"/>' },
  { id: 'i-refresh', content: '<path d="M20 11a8 8 0 0 0-14-4L4 9M4 4v5h5M4 13a8 8 0 0 0 14 4l2-2M20 20v-5h-5"/>' },
  { id: 'i-shield', content: '<path d="M12 3 5 6v5c0 4.5 3 7.5 7 10 4-2.5 7-5.5 7-10V6z"/><path d="m9 12 2 2 4-4"/>' },
  { id: 'i-alert', content: '<path d="M12 4 3 20h18zM12 9v5M12 17h.01"/>' },
  { id: 'i-info', content: '<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/>' },
  { id: 'i-clock', content: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>' },
  { id: 'i-server', content: '<path d="M5 4h14v6H5zM5 14h14v6H5zM8 7h.01M8 17h.01M16 7h.01M16 17h.01"/>' },
  { id: 'i-route', content: '<circle cx="5" cy="18" r="2"/><circle cx="12" cy="6" r="2"/><circle cx="19" cy="18" r="2"/><path d="m6.8 16.2 3.8-8.2M13.4 8l3.8 8.2"/>' },
  { id: 'i-key', content: '<circle cx="14" cy="10" r="4"/><path d="M10.5 13.5 4 20v2h3v-2h2v-2h2l1-1"/>' },
  { id: 'i-wallet', content: '<path d="M4 7a2 2 0 0 1 2-2h12v4M4 7v10a2 2 0 0 0 2 2h14V9H6a2 2 0 0 1-2-2Z"/><path d="M15.5 13.5h2.5"/>' },
  { id: 'i-check', content: '<path d="m5 12 4 4L19 6"/>' },
  { id: 'i-archive', content: '<path d="M4 7h16v4H4zM6 11v9h12v-9M9 15h6"/>' },
  { id: 'i-plus', content: '<path d="M12 5v14M5 12h14"/>' },
  { id: 'i-card', content: '<path d="M3 6h18v12H3zM3 10h18"/>' },
  { id: 'i-home', content: '<path d="M3 10.5 12 3l9 7.5V20a1 1 0 0 1-1 1h-5v-6H9v6H4a1 1 0 0 1-1-1z"/>' },
  { id: 'i-sliders', content: '<path d="M4 7h10M18 7h2M4 17h2M10 17h10M14 4v6M8 14v6"/>' },
  { id: 'i-laptop', content: '<path d="M5 5h14v10H5zM3 19h18l-2-4H5z"/>' },
  { id: 'i-phone', content: '<path d="M8 3h8v18H8zM11 18h2"/>' },
  { id: 'i-tablet', content: '<path d="M5 3h14v18H5zM10 18h4"/>' },
  { id: 'i-globe', content: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c3 3 3 15 0 18M12 3c-3 3-3 15 0 18"/>' },
  { id: 'i-download', content: '<path d="M12 4v11M8 11l4 4 4-4M5 20h14"/>' },
  { id: 'i-copy', content: '<path d="M9 9h10v11H9zM5 15V4h10"/>' },
  { id: 'i-arrow', content: '<path d="M5 12h14M13 6l6 6-6 6"/>' },
  { id: 'i-chevron-left', content: '<path d="m14.5 6-6 6 6 6"/>' },
  { id: 'i-chevron-right', content: '<path d="m9.5 6 6 6-6 6"/>' },
  { id: 'i-users', content: '<circle cx="9" cy="8" r="3"/><path d="M3 20c0-3 2.5-5 6-5s6 2 6 5M16 5.5a3 3 0 0 1 0 5.8M17 15c2.3.5 4 2.2 4 5"/>' },
  { id: 'i-roles', content: '<path d="M12 3 4 7v5c0 4 3 7.5 8 9 5-1.5 8-5 8-9V7z"/><path d="M9 12h6M12 9v6"/>' },
  { id: 'i-nodes', content: '<rect x="4" y="5" width="16" height="6" rx="1"/><rect x="4" y="14" width="16" height="6" rx="1"/><path d="M8 8h.01M8 17h.01"/>' },
  { id: 'i-monitor', content: '<path d="M3 12h4l2-6 4 12 2-6h6"/>' },
  { id: 'i-logout', content: '<path d="M10 4H5v16h5M14 8l4 4-4 4M8 12h10"/>' },
  { id: 'i-lock', content: '<rect x="5" y="10" width="14" height="10" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/>' },
  { id: 'i-eye', content: '<path d="M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>' },
];

export function IconSprite() {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" className="av-sr-only" aria-hidden="true" focusable="false">
      {SYMBOLS.map((symbol) => (
        <symbol key={symbol.id} id={symbol.id} viewBox="0 0 24 24" dangerouslySetInnerHTML={{ __html: symbol.content }} />
      ))}
    </svg>
  );
}

export type IconName =
  | 'menu' | 'search' | 'close' | 'inbox' | 'bell' | 'refresh' | 'shield' | 'alert' | 'info'
  | 'clock' | 'server' | 'route' | 'key' | 'wallet' | 'check' | 'archive' | 'plus' | 'card'
  | 'home' | 'sliders' | 'laptop' | 'phone' | 'tablet' | 'globe' | 'download' | 'copy'
  | 'arrow' | 'chevron-left' | 'chevron-right' | 'users' | 'roles' | 'nodes' | 'monitor'
  | 'logout' | 'lock' | 'eye';

export function Icon({ name, className = '', ...rest }: { name: IconName; className?: string } & SVGProps<SVGSVGElement>) {
  return (
    <svg className={`av-icon ${className}`.trim()} aria-hidden="true" {...rest}>
      <use href={`#i-${name}`} />
    </svg>
  );
}

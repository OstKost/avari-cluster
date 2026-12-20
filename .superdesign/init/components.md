# Shared UI components

This repository is a static HTML/CSS/JS design-system prototype. The shared primitive styles live in `design-system/components/ui-kit.css`; admin-specific patterns live in `design-system/components/admin.css`. Behavior lives in `design-system/components/ui-kit.js` and `design-system/components/admin.js`.

## Shared primitives (from `design-system/components/ui-kit.css`)

- `.av-btn` with variants `--primary`, `--secondary`, `--ghost`, `--soft`, `--danger`, `--full`, `--icon`, `--sm`, `--lg`; press moves down 1px, hover uses glow.
- `.av-field`, `.av-input`, `.av-select`, `.av-textarea`, `.av-search`, `.av-help`, `.av-error`.
- `.av-segmented`, `.av-switch`, `.av-tabs`, `.av-tab`, `.av-tab__count`.
- `.av-badge` variants success/warning/danger/info/neutral, `.av-avatar`, `.av-notice` variants, `.av-card` variants.
- `.av-amount`, `.av-currency`, `.av-balance`, `.av-progress-stack`, `.av-legend`, `.av-detail-grid`.
- `.av-nav`, `.av-nav__item`, animated `.av-nav-icon` / `.av-nav-svg` (trace-on-hover, fill-on-active), `.av-nav__badge`, `.av-theme-switch`.
- Personal cabinet shell `.lk-shell`, `.lk-sidebar`, `.lk-topbar`, `.lk-grid`, `.lk-feed`, `.lk-rail`, `.lk-bottom-nav`, key cards `.av-key-card`.
- Overlay/sheet/modal `.av-overlay`, `.av-sheet`, `.av-sheet--desktop`, `.av-sheet__head/__actions/__handle`.
- States `.av-skeleton`, `.av-state-card`, `.av-choice-list`, `.av-choice`.

## Admin patterns (from `design-system/components/admin.css`)

- `.ad-shell`, `.ad-sidebar`, `.ad-topbar`, `.ad-content`, `.ad-panel`, `.ad-api`, `.ad-search`, `.ad-admin`.
- Monitoring zones `.av-zone` + `--critical/--warning/--healthy`, `.av-zone__body`, `.av-zone__chevron`.
- Issue card `.ad-issue` with `.ad-issue__meta`, `.ad-issue__actions`, `.ad-issue__confirmed`.
- Healthcare rows `.ad-health-list`, `.ad-health-row`.
- Tables `.ad-table-wrap`, `.ad-table`, `.ad-table--stack` (labelled records on mobile).
- Role matrix `.ad-matrix-panel`, `.ad-matrix__toolbar`, `.ad-matrix__scroll`, `.ad-matrix`, `.ad-matrix__cell`, `.ad-matrix__check`, `.ad-matrix__ui`; view mode shows ✓/—, edit mode uses checkboxes and exclusive column lock.
- Requests/payments `.ad-card-grid`, `.ad-request`, `.ad-payment`, `.ad-payment-list`, `.ad-history-list`, `.ad-history-row`.
- Billing `.ad-stat`, `.ad-stat__value`, `.ad-billing-formula`, `.ad-billing-stack`.
- Confirm content `.ad-confirm-target`, `.ad-confirm-list`.
- Responsive rules: sidebar 240px desktop, 72px collapsed at 1024-1279, off-canvas drawer <=1023, stacked tables and compact topbar <=767.

## Full source: `design-system/components/ui-kit.css`

```css
@import url("../tokens/tokens.css");
@import url("https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600;700&family=JetBrains+Mono:wght@400;500&family=Manrope:wght@500;600;700&display=swap");

/* ==========================================================================
   Avari Cluster — UI Kit
   Personal cabinet components built on design-system/tokens/tokens.css
   ========================================================================== */

*, *::before, *::after { box-sizing: border-box; }
html { scroll-behavior: smooth; }
body {
  margin: 0;
  background: var(--color-bg-canvas);
  color: var(--color-text-primary);
  font-family: var(--font-body);
  font-size: var(--text-base);
  line-height: var(--leading-normal);
  -webkit-font-smoothing: antialiased;
  -moz-osx-font-smoothing: grayscale;
  transition: background-color 250ms ease, color 250ms ease;
}
button, input, select, textarea { font: inherit; }
button { color: inherit; }
a { color: var(--color-text-link); }
img, svg { max-width: 100%; }
:focus-visible { outline: 2px solid var(--color-focus-ring); outline-offset: 2px; }
::selection { background: var(--color-action-primary-soft); }

h1, h2, h3, h4, p { margin: 0; }
h1, h2, h3, h4 { font-family: var(--font-display); font-weight: 600; }
h1 { font-size: clamp(32px, 4.4vw, 44px); line-height: 1.05; letter-spacing: var(--tracking-tight); text-wrap: balance; }
h2 { font-size: clamp(24px, 2.8vw, 34px); line-height: 1.1; letter-spacing: var(--tracking-heading); }
h3 { font-size: 20px; line-height: 1.25; letter-spacing: -0.015em; }

.av-icon { width: 20px; height: 20px; flex: none; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; }
.av-icon--sm { width: 16px; height: 16px; }
.av-icon--lg { width: 24px; height: 24px; }

.av-eyebrow { color: var(--color-text-muted); font: 500 12px/16px var(--font-mono); letter-spacing: var(--tracking-wide); text-transform: uppercase; overflow-wrap: anywhere; }
.av-muted { color: var(--color-text-muted); }
.av-secondary { color: var(--color-text-secondary); }
.av-small { font-size: var(--text-sm); }
.av-muted, .av-secondary, .av-small { overflow-wrap: anywhere; }
.av-xs { font-size: var(--text-xs); }
.av-mono { font-family: var(--font-mono); font-size: 13px; }
.av-nums { font-variant-numeric: tabular-nums; }
.av-stack { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-4); }
.av-stack > * { min-width: 0; }
.av-stack--sm { gap: var(--space-2); }
.av-stack--lg { gap: var(--space-6); }
.av-row { display: flex; align-items: center; gap: var(--space-3); flex-wrap: wrap; }
.av-row > * { min-width: 0; max-width: 100%; }
.av-row--nowrap { flex-wrap: nowrap; }
.av-between { justify-content: space-between; }
.av-grow { flex: 1 1 auto; min-width: 0; }
.av-sr-only {
  position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px;
  overflow: hidden; clip: rect(0, 0, 0, 0); white-space: nowrap; border: 0;
}

/* ---------- Buttons ---------- */
.av-btn {
  display: inline-flex; align-items: center; justify-content: center; gap: 8px;
  min-height: var(--control-height-md); padding: 0 16px;
  border: 1px solid transparent; border-radius: var(--radius-md);
  background: transparent; color: var(--color-text-primary);
  font-size: var(--text-sm); font-weight: 600; line-height: 1.2;
  text-decoration: none; white-space: normal; text-wrap: balance; overflow-wrap: anywhere; max-width: 100%;
  cursor: pointer;
  transition: background-color var(--duration-normal) var(--ease-out),
    border-color var(--duration-normal) var(--ease-out),
    color var(--duration-normal) var(--ease-out),
    box-shadow var(--duration-normal) var(--ease-out),
    transform var(--duration-fast) var(--ease-out);
}
.av-btn:hover { text-decoration: none; }
.av-btn:active { transform: translateY(1px); }
.av-btn:disabled, .av-btn[aria-disabled="true"] { opacity: .48; cursor: not-allowed; pointer-events: none; transform: none; }
.av-btn--sm { min-height: 36px; padding: 0 12px; border-radius: var(--radius-sm); font-size: 13px; }
.av-btn--lg { min-height: var(--control-height-lg); padding: 0 20px; }
.av-btn--primary {
  background: var(--color-action-primary);
  color: var(--color-action-on-primary);
  border-color: color-mix(in srgb, var(--color-fx-hover) 42%, transparent);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.08);
}
.av-btn--primary:hover {
  background: var(--color-action-primary-hover);
  border-color: var(--color-fx-hover);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.08), 0 12px 28px -18px var(--color-fx-hover);
}
.av-btn--primary:active { background: var(--color-action-primary-active); }

/* Priority button: reserved for the single most important action on a screen.
   ::before — soft Tide glow shifted down; ::after — opaque fill + 1px rotating
   conic ring. Both layers stay hidden until hover or keyboard focus. */
@property --av-priority-angle {
  syntax: "<angle>";
  inherits: false;
  initial-value: 0deg;
}
.av-btn--priority {
  --av-priority-navy: var(--color-priority-navy);
  --av-priority-cyan: var(--color-priority-cyan);
  --av-priority-amber: var(--color-priority-amber);
  --av-priority-ring-navy: color-mix(in srgb, var(--av-priority-navy) 72%, var(--color-action-primary-active));
  --av-priority-ring-cyan: color-mix(in srgb, var(--av-priority-cyan) 72%, var(--color-action-primary-active));
  --av-priority-ring-amber: color-mix(in srgb, var(--av-priority-amber) 72%, var(--color-action-primary-active));
  --av-priority-angle: 0deg;
  position: relative;
  z-index: 0;
  background-color: var(--color-action-primary);
  color: var(--color-action-on-primary);
  border-color: transparent;
  box-shadow: none;
}
.av-btn--priority:hover {
  background-color: var(--color-action-primary);
  border-color: transparent;
  box-shadow: none;
}
.av-btn--priority:active { background-color: var(--color-action-primary-active); }
.av-btn--priority::before,
.av-btn--priority::after {
  content: "";
  position: absolute;
  pointer-events: none;
  opacity: 0;
  transition: opacity var(--duration-slow) var(--ease-out);
  animation: av-priority-spin var(--duration-spin) linear infinite;
  animation-play-state: paused;
}
.av-btn--priority::before {
  left: 3px; right: 3px; top: 8px; bottom: -8px;
  z-index: -2;
  border-radius: inherit;
  background: conic-gradient(
    from var(--av-priority-angle) at 50% 50%,
    var(--av-priority-navy),
    var(--av-priority-cyan),
    var(--av-priority-amber),
    var(--av-priority-navy)
  );
  filter: blur(15px);
}
.av-btn--priority::after {
  inset: -1px;
  z-index: -1;
  border-radius: inherit;
  border: 1px solid transparent;
  background-image:
    linear-gradient(var(--color-action-primary), var(--color-action-primary)),
    conic-gradient(
      from var(--av-priority-angle) at 50% 50%,
      var(--av-priority-ring-navy),
      var(--av-priority-ring-cyan),
      var(--av-priority-ring-amber),
      var(--av-priority-ring-navy)
    );
  background-origin: padding-box, border-box;
  background-clip: padding-box, border-box;
  background-repeat: no-repeat;
}
.av-btn--priority:hover::before,
.av-btn--priority:focus-visible::before {
  opacity: 0.55;
  animation-play-state: running;
}
.av-btn--priority:hover::after,
.av-btn--priority:focus-visible::after {
  opacity: 1;
  animation-play-state: running;
}
@keyframes av-priority-spin {
  from { --av-priority-angle: 0deg; }
  to { --av-priority-angle: 360deg; }
}

.av-btn--secondary { border-color: var(--color-border-strong); color: var(--color-text-primary); }
.av-btn--secondary:hover { background: var(--color-surface-hover); }
.av-btn--ghost { color: var(--color-text-secondary); }
.av-btn--ghost:hover { background: var(--color-surface-hover); color: var(--color-text-primary); }
.av-btn--soft { background: color-mix(in srgb, var(--color-fx-hover) 14%, transparent); color: var(--color-fx-hover); border-color: color-mix(in srgb, var(--color-fx-hover) 30%, transparent); }
.av-btn--danger { border-color: var(--color-status-danger); background: var(--color-status-danger-soft); color: var(--color-status-danger); }
.av-btn--danger:hover { background: color-mix(in srgb, var(--color-status-danger-soft) 70%, var(--color-status-danger) 10%); box-shadow: 0 0 0 1px color-mix(in srgb, var(--color-status-danger) 30%, transparent), 0 0 24px -14px var(--color-status-danger); }
.av-btn--full { width: 100%; }
.av-btn--icon { width: 44px; height: 44px; padding: 0; border-radius: var(--radius-full); border-color: var(--color-border-default); background: var(--color-surface-raised); color: var(--color-text-secondary); flex: none; }
.av-btn--icon:hover { background: var(--color-surface-hover); color: var(--color-text-primary); }
.av-btn__spinner {
  width: 16px; height: 16px; border-radius: 50%;
  border: 2px solid var(--color-fx-loading); border-right-color: transparent;
  animation: av-spin .8s linear infinite;
}
@keyframes av-spin { to { transform: rotate(360deg); } }

/* ---------- Fields ---------- */
.av-field { display: grid; gap: var(--space-2); min-width: 0; }
.av-field > label, .av-field__label { font-size: var(--text-sm); font-weight: 500; color: var(--color-text-primary); overflow-wrap: anywhere; }
.av-input, .av-select, .av-textarea {
  width: 100%; min-height: var(--control-height-md); padding: 10px 14px;
  background: var(--color-surface-input); color: var(--color-text-primary);
  border: 1px solid var(--color-border-default); border-radius: var(--radius-md);
  transition: background-color var(--duration-normal) var(--ease-out), border-color var(--duration-normal) var(--ease-out), color var(--duration-normal) var(--ease-out), box-shadow var(--duration-normal) var(--ease-out);
}
.av-textarea { min-height: 112px; resize: vertical; }
.av-input::placeholder, .av-textarea::placeholder { color: var(--color-text-muted); }
.av-input:hover, .av-select:hover, .av-textarea:hover { border-color: var(--color-border-strong); }
.av-input:focus, .av-select:focus, .av-textarea:focus { outline: none; border-color: var(--color-border-focus); box-shadow: var(--shadow-focus); }
.av-input[aria-invalid="true"] { border-color: var(--color-status-danger); }
.av-input:disabled, .av-select:disabled, .av-textarea:disabled { opacity: .55; cursor: not-allowed; }
.av-help { font-size: 13px; line-height: 1.45; color: var(--color-text-muted); overflow-wrap: anywhere; }
.av-error { font-size: 13px; line-height: 1.45; color: var(--color-status-danger); overflow-wrap: anywhere; }
.av-search { position: relative; }
.av-search .av-icon { position: absolute; left: 14px; top: 50%; transform: translateY(-50%); color: var(--color-text-muted); pointer-events: none; }
.av-search .av-input { padding-left: 42px; }
.av-select { appearance: none; padding-right: 40px; background-image: linear-gradient(45deg, transparent 50%, currentColor 50%), linear-gradient(135deg, currentColor 50%, transparent 50%); background-position: calc(100% - 19px) 50%, calc(100% - 14px) 50%; background-size: 5px 5px, 5px 5px; background-repeat: no-repeat; }

/* ---------- Segmented / switch / tabs / checkbox ---------- */
.av-segmented { display: inline-flex; flex-wrap: wrap; max-width: 100%; padding: 4px; gap: 4px; border: 1px solid var(--color-border-default); border-radius: var(--radius-full); background: var(--color-surface-raised); }
.av-segmented button {
  min-height: 36px; padding: 0 14px; border: 0; border-radius: var(--radius-full);
  background: transparent; color: var(--color-text-secondary); font-size: var(--text-sm); font-weight: 500; cursor: pointer;
  transition: background-color var(--duration-normal) var(--ease-out), color var(--duration-normal) var(--ease-out);
}
.av-segmented button:hover { color: var(--color-text-primary); }
.av-segmented button[aria-pressed="true"], .av-segmented button[aria-selected="true"] { background: var(--color-surface-selected); color: var(--color-text-primary); }
.av-segmented--primary button[aria-pressed="true"], .av-segmented--primary button[aria-selected="true"] { background: var(--color-action-primary); color: var(--color-action-on-primary); }

.av-switch { display: inline-flex; align-items: center; gap: 10px; cursor: pointer; }
.av-switch input { position: absolute; opacity: 0; pointer-events: none; }
.av-switch__track { width: 44px; height: 26px; border-radius: 999px; background: var(--color-border-strong); padding: 3px; transition: background-color var(--duration-normal) var(--ease-out), box-shadow var(--duration-normal) var(--ease-out); flex: none; }
.av-switch__track::after { content: ""; display: block; width: 20px; height: 20px; border-radius: 50%; background: var(--color-bg-canvas); box-shadow: var(--shadow-sm); transition: transform var(--duration-normal) var(--ease-standard); }
.av-switch input:checked + .av-switch__track { background: var(--color-action-primary); box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--color-fx-hover) 50%, transparent); }
.av-switch input:checked + .av-switch__track::after { transform: translateX(18px); }
.av-switch input:focus-visible + .av-switch__track { outline: 2px solid var(--color-focus-ring); outline-offset: 2px; }

.av-tabs { position: relative; display: flex; align-items: center; gap: 4px; border-bottom: 1px solid var(--color-border-subtle); overflow-x: auto; scrollbar-width: none; }
.av-tabs::-webkit-scrollbar { display: none; }
.av-tab {
  position: relative; flex: none; display: inline-flex; align-items: center; gap: 8px;
  min-height: 44px; padding: 0 12px; border: 0; background: transparent;
  color: var(--color-text-muted); font-size: var(--text-sm); font-weight: 500; cursor: pointer;
  transition: color var(--duration-normal) var(--ease-out);
}
.av-tab:hover { color: var(--color-text-primary); }
.av-tab[aria-selected="true"] { color: var(--color-text-primary); }
.av-tabs__indicator {
  position: absolute; left: 0; bottom: -1px; height: 2px; width: 0; border-radius: 2px;
  background: var(--color-fx-hover); opacity: 0; pointer-events: none;
  transform: translateX(0);
  transition: transform var(--duration-slow) var(--ease-standard), width var(--duration-slow) var(--ease-standard), opacity var(--duration-normal) var(--ease-out), background-color var(--duration-normal) var(--ease-out);
}
.av-tabs__indicator.is-ready { opacity: 1; }
.av-tab__count { display: inline-grid; place-items: center; min-width: 20px; height: 20px; padding: 0 6px; border-radius: 999px; background: var(--color-surface-raised); color: var(--color-text-secondary); font: 500 11px/1 var(--font-mono); }

/* ---------- Badge / avatar / notice ---------- */
.av-badge {
  display: inline-flex; align-items: center; gap: 6px; min-height: 28px; padding: 4px 12px; max-width: 100%;
  border-radius: var(--radius-full); font-size: 12px; font-weight: 600; line-height: 1.2; white-space: normal; text-wrap: balance; overflow-wrap: anywhere;
}
.av-badge__dot { width: 7px; height: 7px; border-radius: 50%; background: currentColor; flex: none; }
.av-badge--success { background: var(--color-status-success-soft); color: var(--color-status-success); }
.av-badge--warning { background: var(--color-status-warning-soft); color: var(--color-status-warning); }
.av-badge--danger { background: var(--color-status-danger-soft); color: var(--color-status-danger); }
.av-badge--info { background: var(--color-status-info-soft); color: var(--color-status-info); }
.av-badge--neutral { background: var(--color-status-neutral-soft); color: var(--color-status-neutral); }

.av-avatar {
  display: inline-grid; place-items: center; width: 44px; height: 44px; flex: none;
  border-radius: 50%; background: color-mix(in srgb, var(--color-fx-hover) 16%, transparent); color: var(--color-fx-hover);
  font-family: var(--font-display); font-size: 16px; font-weight: 600; letter-spacing: -0.02em;
}
.av-avatar--sm { width: 36px; height: 36px; font-size: 14px; }
.av-avatar--lg { width: 56px; height: 56px; font-size: 20px; }

.av-notice {
  display: flex; gap: 12px; align-items: flex-start;
  padding: 14px 16px; border: 1px solid var(--color-border-default); border-radius: var(--radius-md);
  background: var(--color-surface-raised); color: var(--color-text-secondary); font-size: var(--text-sm); line-height: 1.45;
}
.av-notice .av-icon { margin-top: 1px; color: var(--color-status-info); }
.av-notice strong { display: block; color: var(--color-text-primary); font-weight: 600; margin-bottom: 2px; }
.av-notice > div { min-width: 0; flex: 1 1 auto; overflow-wrap: anywhere; }
.av-notice--warning { background: var(--color-status-warning-soft); border-color: color-mix(in srgb, var(--color-status-warning) 35%, transparent); }
.av-notice--warning .av-icon { color: var(--color-status-warning); }
.av-notice--danger { background: var(--color-status-danger-soft); border-color: color-mix(in srgb, var(--color-status-danger) 35%, transparent); }
.av-notice--danger .av-icon { color: var(--color-status-danger); }
.av-notice--success { background: var(--color-status-success-soft); border-color: color-mix(in srgb, var(--color-status-success) 35%, transparent); }
.av-notice--success .av-icon { color: var(--color-status-success); }

/* ---------- Cards ---------- */
.av-card {
  min-width: 0; padding: var(--space-6);
  background: var(--color-surface-default); border: 1px solid var(--color-border-default);
  border-radius: var(--radius-lg); transition: border-color var(--duration-normal) var(--ease-out), background-color var(--duration-normal) var(--ease-out), color var(--duration-normal) var(--ease-out), box-shadow var(--duration-normal) var(--ease-out), transform var(--duration-normal) var(--ease-out);
}
.av-card--raised { background: var(--color-surface-raised); }
.av-card--compact { padding: var(--space-4); border-radius: var(--radius-md); }
.av-card--glass { background: color-mix(in srgb, var(--color-surface-default) 78%, transparent); backdrop-filter: blur(16px); }
.av-card--interactive { cursor: pointer; }
.av-card--interactive:hover { border-color: color-mix(in srgb, var(--color-fx-hover) 42%, var(--color-border-default)); box-shadow: 0 0 0 1px color-mix(in srgb, var(--color-fx-hover) 16%, transparent), 0 0 28px -14px var(--color-fx-hover); }
.av-card__head { display: flex; align-items: flex-start; justify-content: space-between; flex-wrap: wrap; gap: 12px 16px; margin-bottom: 16px; }
.av-card__head > * { min-width: 0; }
.av-card__title { font-family: var(--font-display); font-size: 20px; font-weight: 600; line-height: 1.25; letter-spacing: -0.015em; overflow-wrap: anywhere; }
.av-card__sub { margin-top: 4px; color: var(--color-text-muted); font-size: var(--text-sm); overflow-wrap: anywhere; }

/* ---------- Currency / billing ---------- */
.av-currency { width: 1em; height: 1em; display: inline-block; vertical-align: -0.08em; color: var(--color-currency); }
.av-amount { display: inline-flex; align-items: baseline; gap: 6px; font-variant-numeric: tabular-nums; white-space: nowrap; }
.av-amount strong { font-family: var(--font-display); font-weight: 600; letter-spacing: -0.03em; }
.av-amount--lg strong { font-size: 44px; line-height: 1; }
.av-amount--md strong { font-size: 28px; line-height: 1.05; }
.av-amount--sm strong { font-size: 18px; line-height: 1.1; }
.av-balance { display: grid; gap: 6px; }
.av-balance__label { font-size: 12px; color: var(--color-text-muted); }
.av-balance__value { color: var(--color-text-primary); }
.av-balance__value--negative { color: var(--color-status-danger); }
.av-balance__meta { font-size: 12px; color: var(--color-text-muted); }
.av-progress-stack {
  --segment-1: var(--color-chart-profile);
  --segment-2: var(--color-action-secondary);
  --segment-3: var(--color-text-muted);
  position: relative; isolation: isolate;
  display: grid; grid-template-columns: 37.5fr 37.5fr 25fr; gap: 0;
  height: 10px; border-radius: 999px; overflow: visible; background: transparent;
}
.av-progress-stack::before {
  content: ""; position: absolute; inset: 0; z-index: -1; border-radius: 999px; pointer-events: none;
  background: linear-gradient(90deg,
    color-mix(in srgb, var(--segment-1) 70%, transparent) 0 37.5%,
    color-mix(in srgb, var(--segment-2) 70%, transparent) 37.5% 75%,
    color-mix(in srgb, var(--segment-3) 70%, transparent) 75% 100%);
  filter: blur(8px);
}
.av-progress-stack span {
  --segment-color: var(--segment-3);
  min-width: 0;
  background: linear-gradient(180deg, color-mix(in srgb, var(--segment-color) 76%, white 24%) 0%, var(--segment-color) 55%, color-mix(in srgb, var(--segment-color) 86%, var(--color-bg-canvas)) 100%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.22);
}
.av-progress-stack span:nth-child(1) { --segment-color: var(--segment-1); border-radius: 999px 0 0 999px; }
.av-progress-stack span:nth-child(2) { --segment-color: var(--segment-2); }
.av-progress-stack span:nth-child(3) { --segment-color: var(--segment-3); border-radius: 0 999px 999px 0; }
.av-legend { display: flex; flex-wrap: wrap; gap: 8px 14px; font-size: 12px; color: var(--color-text-secondary); }
.av-legend i { display: inline-block; width: 8px; height: 8px; border-radius: 2px; margin-right: 6px; }

/* ---------- Sidebar / navigation ---------- */
.av-brand { display: inline-flex; align-items: center; gap: 10px; font-family: var(--font-display); font-weight: 700; letter-spacing: -0.03em; color: var(--color-text-primary); text-decoration: none; }
.av-brand__mark { width: 34px; height: 34px; border-radius: 11px; display: grid; place-items: center; background: var(--color-action-primary); color: var(--color-action-on-primary); box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--color-fx-hover) 42%, transparent); font-size: 17px; font-weight: 700; flex: none; }
.av-brand small { display: block; margin-top: 1px; color: var(--color-text-muted); font: 500 10px/1.2 var(--font-mono); letter-spacing: .08em; text-transform: uppercase; }

.av-nav { display: grid; grid-template-columns: minmax(0, 1fr); gap: 4px; }
.av-nav > * { min-width: 0; }
.av-nav__item {
  display: flex; align-items: center; gap: 12px; min-height: 44px; padding: 0 12px;
  border-radius: var(--radius-md); color: var(--color-text-secondary); text-decoration: none;
  font-size: var(--text-sm); font-weight: 500;
  transition: background-color var(--duration-normal) var(--ease-out), border-color var(--duration-normal) var(--ease-out), color var(--duration-normal) var(--ease-out);
}
.av-nav__item:hover { background: var(--color-surface-hover); color: var(--color-text-primary); }
.av-nav__item[aria-current="page"] { background: var(--color-surface-selected); color: var(--color-text-primary); }
.av-nav__item[aria-current="page"] .av-icon { color: var(--color-fx-hover); }
.av-nav__badge { margin-left: auto; min-width: 22px; height: 22px; padding: 0 6px; display: inline-grid; place-items: center; border-radius: 999px; background: var(--color-fx-attention); color: var(--color-on-fx); font: 600 11px/1 var(--font-mono); }

/* Animated menu icons (trace-on-hover, fill-on-active) */
.av-nav-icon { display: inline-flex; align-items: center; justify-content: center; width: 22px; height: 22px; flex: none; }
.av-nav-svg {
  display: block; width: 22px; height: 22px; flex: none; overflow: visible;
  color: currentColor; transform-origin: 50% 60%;
  transition: color var(--duration-normal) var(--ease-out);
}
.av-nav-svg .ni-stroke { stroke-dasharray: 1 1; }
.av-nav-svg .ni-fill { opacity: 0; transition: opacity 0.28s ease; }
.av-nav-svg .ni-cut { opacity: 1; transition: opacity 0.28s ease; }
.av-nav-svg.is-active .ni-fill { opacity: 1; transition-delay: var(--ni-delay, 0s); }
.av-nav-svg.is-active .ni-cut { opacity: 0; transition-delay: var(--ni-delay, 0s); }
.av-nav-svg[data-hold="1"] .ni-fill { opacity: 0 !important; transition: none !important; }
.av-nav-svg[data-hold="1"] .ni-cut { opacity: 1 !important; transition: none !important; }
.av-nav-svg .ni-tip { pointer-events: none; fill: var(--color-fx-hover); stroke: var(--color-fx-hover); stroke-width: 0.9; opacity: 0; }
.av-nav-svg.is-activated { animation: avNcPop 0.5s cubic-bezier(0.34, 1.56, 0.64, 1); }
@keyframes avNcPop {
  0% { scale: 1; }
  35% { scale: 0.82; }
  70% { scale: 1.12; }
  100% { scale: 1; }
}
.av-nav__item:hover .av-nav-svg,
.lk-bottom-nav a:hover .av-nav-svg,
.av-nav__item[aria-current="page"] .av-nav-svg,
.lk-bottom-nav a[aria-current="page"] .av-nav-svg { color: var(--color-fx-hover); }
.lk-bottom-nav__primary .av-nav-svg { color: var(--color-action-on-primary); }
.lk-bottom-nav__primary:hover .av-nav-svg { color: var(--color-fx-hover); }

.av-theme-switch { display: inline-flex; flex-wrap: wrap; max-width: 100%; padding: 4px; gap: 4px; border: 1px solid var(--color-border-default); border-radius: var(--radius-full); background: var(--color-surface-raised); }
.av-theme-switch button { min-height: 32px; min-width: 0; max-width: 100%; padding: 4px 10px; border: 0; border-radius: var(--radius-full); background: transparent; color: var(--color-text-muted); font-size: 12px; font-weight: 500; line-height: 1.25; white-space: normal; overflow-wrap: anywhere; cursor: pointer; }
.av-theme-switch button:hover { color: var(--color-text-primary); }
.av-theme-switch button[aria-pressed="true"] { background: var(--color-surface-selected); color: var(--color-text-primary); }

/* ---------- Personal cabinet shell ---------- */
.lk-shell { position: relative; min-height: 100dvh; display: grid; grid-template-columns: var(--lk-sidebar-width) minmax(0, 1fr); }
.lk-ambient {
  position: fixed; inset: 0; z-index: 0; pointer-events: none; overflow: hidden;
  background:
    radial-gradient(52% 46% at 12% 8%, var(--color-ambient-a), transparent 68%),
    radial-gradient(46% 42% at 88% 16%, var(--color-ambient-b), transparent 70%),
    radial-gradient(64% 54% at 56% 92%, var(--color-ambient-c), transparent 72%);
  opacity: .9;
  animation: av-ambient-drift var(--duration-ambient) ease-in-out infinite alternate;
}
@keyframes av-ambient-drift {
  to { transform: translate3d(0, -10px, 0) scale(1.03); }
}
.lk-sidebar {
  position: sticky; top: 0; z-index: 2; height: 100dvh; overflow-y: auto;
  display: flex; flex-direction: column; gap: 22px; padding: 24px 16px;
  background: color-mix(in srgb, var(--color-bg-subtle) 78%, transparent);
  border-right: 1px solid var(--color-border-subtle);
  backdrop-filter: blur(20px);
}
.lk-sidebar__top { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 0 6px; }
.lk-profile { display: flex; align-items: center; gap: 12px; min-width: 0; padding: 12px; border: 1px solid var(--color-border-subtle); border-radius: var(--radius-lg); background: color-mix(in srgb, var(--color-surface-default) 65%, transparent); }
.lk-profile__info { flex: 1 1 auto; min-width: 0; display: grid; gap: 3px; }
.lk-profile__name { font-weight: 600; font-size: var(--text-sm); line-height: 1.3; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lk-profile__meta { display: flex; align-items: center; flex-wrap: wrap; gap: 6px 8px; min-width: 0; }
.lk-profile__handle { flex: 1 1 48px; min-width: 0; color: var(--color-text-muted); font: 400 12px/1.3 var(--font-mono); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lk-profile .av-badge { flex: 0 0 auto; max-width: 100%; min-height: 24px; padding: 0 9px; font-size: 11px; }
.av-sheet .lk-profile__handle { overflow: visible; text-overflow: clip; white-space: normal; overflow-wrap: anywhere; }
.lk-sidebar__spacer { flex: 1 1 auto; min-height: 8px; }
.lk-sidebar__balance { padding: 14px; border: 1px solid var(--color-border-subtle); border-radius: var(--radius-lg); background: color-mix(in srgb, var(--color-surface-default) 65%, transparent); display: grid; gap: 10px; }
.lk-sidebar__footer { display: grid; gap: 10px; padding: 0 4px; }
.lk-sidebar__footer .av-theme-switch { width: 100%; }
.lk-sidebar__footer .av-theme-switch button { flex: 1; }

.lk-content { position: relative; z-index: 1; min-width: 0; padding: 0 32px 56px; }
.lk-topbar {
  position: sticky; top: 0; z-index: var(--z-sticky);
  min-height: var(--shell-topbar-height); display: flex; align-items: center; justify-content: space-between; gap: 16px;
  margin: 0 -32px 24px; padding: 0 32px;
  background: var(--color-glass-bg); border-bottom: 1px solid var(--color-glass-border); backdrop-filter: blur(18px);
}
.lk-topbar__title { display: flex; align-items: center; gap: 10px; font-weight: 600; font-size: var(--text-sm); }
.lk-topbar__brand { display: none; }
.lk-topbar__actions { display: flex; align-items: center; gap: 10px; }
.lk-api { display: inline-flex; align-items: center; gap: 8px; min-height: 34px; padding: 0 12px; border: 1px solid var(--color-border-subtle); border-radius: var(--radius-full); background: color-mix(in srgb, var(--color-surface-default) 65%, transparent); color: var(--color-text-secondary); font-size: 12px; white-space: nowrap; }
.lk-api__dot { width: 7px; height: 7px; border-radius: 50%; background: var(--color-status-success); box-shadow: 0 0 0 3px var(--color-status-success-soft); }

.lk-grid { max-width: 1040px; margin: 0 auto; display: grid; grid-template-columns: minmax(0, 640px) var(--lk-rail-width); gap: 24px; align-items: start; }
.lk-feed { min-width: 0; display: grid; grid-template-columns: minmax(0, 1fr); gap: 20px; }
.lk-feed > * { min-width: 0; }
.lk-rail { min-width: 0; display: grid; gap: 16px; position: sticky; top: calc(var(--shell-topbar-height) + 24px); }

.lk-greeting { display: flex; align-items: flex-end; justify-content: space-between; gap: 20px; padding: 4px 2px 0; }
.lk-greeting p { margin-top: 8px; color: var(--color-text-muted); font-size: var(--text-sm); }

.lk-hero { position: relative; isolation: isolate; overflow: hidden; padding: 24px; }
.lk-hero::after { content: ""; position: absolute; z-index: 0; width: 220px; height: 220px; right: -80px; top: -110px; border-radius: 50%; background: var(--color-ambient-a); filter: blur(46px); pointer-events: none; }
.lk-hero__stage { position: relative; }
.lk-hero__viewport { overflow: hidden; }
.lk-hero__track { display: flex; width: 100%; align-items: stretch; transition: transform var(--duration-slow) var(--ease-standard); will-change: transform; }
.lk-hero__slide { flex: 0 0 100%; min-width: 0; }
.lk-hero__slide .av-badge { flex: none; white-space: nowrap; }
.lk-hero__body { position: relative; display: grid; gap: 18px; padding-inline: 36px; }
.lk-hero__title { font-size: clamp(22px, 2.2vw, 28px); line-height: 1.15; letter-spacing: -0.02em; overflow-wrap: anywhere; }
.lk-hero__meta { display: flex; flex-wrap: wrap; gap: 8px 18px; color: var(--color-text-secondary); font-size: var(--text-sm); }
.lk-hero__meta span { display: inline-flex; align-items: center; gap: 6px; }
.lk-hero__actions { display: flex; flex-wrap: wrap; gap: 10px; }
.lk-hero__nav {
  position: absolute; top: 50%; z-index: 3; display: grid; place-items: center;
  width: 44px; height: 44px; padding: 0; border-radius: 50%;
  border: 1px solid var(--color-border-default);
  background: color-mix(in srgb, var(--color-surface-default) 78%, transparent);
  color: var(--color-text-secondary); backdrop-filter: blur(12px); cursor: pointer;
  transform: translateY(-50%);
  transition: background-color var(--duration-normal) var(--ease-out), border-color var(--duration-normal) var(--ease-out), color var(--duration-normal) var(--ease-out), box-shadow var(--duration-normal) var(--ease-out);
}
.lk-hero__nav--prev { left: -14px; }
.lk-hero__nav--next { right: -14px; }
.lk-hero__nav .av-icon { width: 18px; height: 18px; }
.lk-hero__nav:hover {
  border-color: color-mix(in srgb, var(--color-fx-hover) 45%, var(--color-border-default));
  background: color-mix(in srgb, var(--color-surface-hover) 84%, transparent);
  color: var(--color-text-primary);
  box-shadow: 0 0 0 1px color-mix(in srgb, var(--color-fx-hover) 14%, transparent), 0 0 20px -10px var(--color-fx-hover);
}
.lk-hero__nav:active { color: var(--color-fx-hover); }
.lk-hero__nav[hidden] { display: none; }
.lk-hero__footer { position: relative; z-index: 2; display: flex; align-items: center; justify-content: center; gap: 10px; margin-top: 14px; }
.lk-hero__footer[hidden] { display: none; }
.lk-hero__dots { display: inline-flex; align-items: center; gap: 6px; }
.lk-hero__dot { width: 6px; height: 6px; border-radius: 999px; background: var(--color-border-strong); transition: width var(--duration-normal) var(--ease-out), background-color var(--duration-normal) var(--ease-out), box-shadow var(--duration-normal) var(--ease-out); }
.lk-hero__dot.is-active { width: 18px; background: var(--color-fx-hover); box-shadow: 0 0 10px -2px var(--color-fx-hover); }
.lk-hero__count { color: var(--color-text-muted); font: 500 11px/1 var(--font-mono); letter-spacing: .04em; font-variant-numeric: tabular-nums; }

.lk-section-head { display: flex; align-items: center; justify-content: space-between; gap: 16px; }
.lk-section-head h2 { font-size: 22px; }
.lk-section-head a { font-size: var(--text-sm); font-weight: 500; white-space: nowrap; }

.lk-keys { display: grid; gap: 12px; min-width: 0; }
.lk-empty { padding: 32px 20px; text-align: center; border: 1px dashed var(--color-border-strong); border-radius: var(--radius-lg); color: var(--color-text-muted); }
.lk-empty strong { display: block; margin-bottom: 6px; color: var(--color-text-primary); font-family: var(--font-display); font-size: 18px; }

/* Key card */
.av-key-card { --hover-glow: var(--color-fx-hover); display: grid; gap: 16px; padding: 18px 20px; background: var(--color-surface-default); border: 1px solid var(--color-border-default); border-radius: var(--radius-lg); min-width: 0; transition: border-color var(--duration-normal) var(--ease-out), background-color var(--duration-normal) var(--ease-out), color var(--duration-normal) var(--ease-out), box-shadow var(--duration-normal) var(--ease-out); }
.av-key-card[data-key-state="active"] { --hover-glow: var(--color-status-success); }
.av-key-card[data-key-state="pending"] { --hover-glow: var(--color-status-warning); }
.av-key-card[data-key-state="draft"] { --hover-glow: var(--color-status-info); }
.av-key-card[data-key-state="archived"] { --hover-glow: var(--color-status-neutral); background: color-mix(in srgb, var(--color-surface-default) 65%, var(--color-bg-subtle)); }
.av-key-card[data-key-state="archived"] .av-key-card__device h3 { color: var(--color-text-secondary); }
.av-key-card:hover { border-color: color-mix(in srgb, var(--hover-glow) 42%, var(--color-border-default)); box-shadow: 0 0 0 1px color-mix(in srgb, var(--hover-glow) 14%, transparent), 0 0 28px -14px var(--hover-glow); }
.av-key-card[hidden] { display: none; }
.av-key-card__head { display: flex; align-items: flex-start; justify-content: space-between; gap: 14px; flex-wrap: wrap; }
.av-key-card__device { display: flex; align-items: center; gap: 12px; min-width: 0; flex: 1 1 180px; }
.av-key-card__device > div { min-width: 0; flex: 1 1 auto; }
.av-key-card__icon { width: 42px; height: 42px; border-radius: 13px; display: grid; place-items: center; flex: none; background: var(--color-surface-raised); color: var(--color-text-secondary); border: 1px solid var(--color-border-subtle); }
.av-key-card__device h3 { font-size: 17px; line-height: 1.25; font-weight: 600; letter-spacing: -0.01em; overflow-wrap: anywhere; }
.av-key-card__device p { margin-top: 3px; color: var(--color-text-muted); font-size: 13px; line-height: 1.35; overflow-wrap: anywhere; }
.av-key-card__meta { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; padding-top: 14px; border-top: 1px solid var(--color-border-subtle); }
.av-key-card__meta span { display: block; margin-bottom: 4px; color: var(--color-text-muted); font-size: 12px; }
.av-key-card__meta strong { display: block; font-size: 13px; font-weight: 500; color: var(--color-text-secondary); overflow-wrap: anywhere; }
.av-key-card__note { display: flex; align-items: flex-start; gap: 8px; color: var(--color-text-muted); font-size: 13px; line-height: 1.45; }
.av-key-card__note > span { min-width: 0; overflow-wrap: anywhere; }
.av-key-card__actions { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.av-key-card__actions .av-btn--ghost { margin-left: auto; }

/* Right rail cards */
.lk-rail .av-card { padding: 18px; border-radius: var(--radius-lg); }
.lk-rail .av-card__head { margin-bottom: 12px; }
.lk-rail .av-card__title { font-size: 16px; }
.lk-server-list { display: grid; gap: 2px; }
.lk-server-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 9px 0; border-top: 1px solid var(--color-border-subtle); font-size: 13px; }
.lk-server-row:first-child { border-top: 0; padding-top: 0; }
.lk-server-row span:first-child { display: flex; align-items: center; gap: 8px; color: var(--color-text-secondary); min-width: 0; }
.lk-server-row strong { font-weight: 500; color: var(--color-text-primary); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lk-dot { width: 8px; height: 8px; border-radius: 50%; flex: none; background: var(--color-status-neutral); }
.lk-dot--healthy { background: var(--color-monitoring-healthy); box-shadow: 0 0 0 3px var(--color-monitoring-healthy-soft); }
.lk-dot--warning { background: var(--color-monitoring-warning); box-shadow: 0 0 0 3px var(--color-monitoring-warning-soft); }
.lk-dot--critical { background: var(--color-monitoring-critical); box-shadow: 0 0 0 3px var(--color-monitoring-critical-soft); }
.lk-event { display: flex; gap: 10px; padding: 10px 0; border-top: 1px solid var(--color-border-subtle); font-size: 13px; line-height: 1.4; }
.lk-event:first-child { border-top: 0; padding-top: 0; }
.lk-event__dot { width: 7px; height: 7px; border-radius: 50%; background: var(--color-fx-hover); margin-top: 5px; flex: none; }
.lk-event__dot--info { background: var(--color-status-info); }
.lk-event time { display: block; margin-top: 3px; color: var(--color-text-muted); font: 400 11px/1.3 var(--font-mono); }
.lk-billing-mini { display: grid; gap: 12px; }
.lk-billing-mini__row { display: flex; align-items: center; justify-content: space-between; gap: 12px; font-size: 13px; color: var(--color-text-secondary); }
.lk-billing-mini__row strong { color: var(--color-text-primary); font-weight: 600; }

/* Bottom nav & mobile topbar */
.lk-bottom-nav { display: none; }
.lk-mobile-brand { display: none; }

/* ---------- Sheet / modal ---------- */
.av-overlay { position: fixed; inset: 0; z-index: var(--z-overlay); background: var(--color-overlay-backdrop); opacity: 0; visibility: hidden; transition: opacity var(--duration-normal) var(--ease-out), background-color var(--duration-normal) var(--ease-out); }
.av-overlay.is-open { opacity: 1; visibility: visible; }
.av-sheet {
  position: fixed; z-index: var(--z-modal); left: 50%; bottom: 0; width: min(560px, calc(100% - 24px)); max-height: var(--sheet-max-height); overflow-y: auto;
  transform: translate(-50%, 18px); opacity: 0; visibility: hidden;
  padding: 24px; background: var(--color-surface-overlay); border: 1px solid var(--color-border-default); border-bottom: 0;
  border-radius: var(--radius-xl) var(--radius-xl) 0 0; box-shadow: var(--shadow-lg);
  transition: transform var(--duration-slow) var(--ease-standard), opacity var(--duration-normal) var(--ease-out), background-color var(--duration-normal) var(--ease-out), border-color var(--duration-normal) var(--ease-out), color var(--duration-normal) var(--ease-out), box-shadow var(--duration-normal) var(--ease-out);
}
.av-sheet.is-open { transform: translate(-50%, 0); opacity: 1; visibility: visible; }
.av-sheet__head { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; margin-bottom: 16px; }
.av-sheet__title { font-family: var(--font-display); font-size: 22px; font-weight: 600; line-height: 1.2; letter-spacing: -0.02em; }
.av-sheet__sub { margin-top: 4px; color: var(--color-text-muted); font-size: var(--text-sm); }
.av-sheet__actions { display: flex; flex-wrap: wrap; gap: 10px; margin-top: 20px; }
.av-sheet__handle { width: 40px; height: 4px; border-radius: 999px; background: var(--color-border-strong); margin: -8px auto 16px; }
.av-sheet--desktop { top: 50%; bottom: auto; transform: translate(-50%, -48%) scale(.98); border-bottom: 1px solid var(--color-border-default); border-radius: var(--radius-lg); transition: transform var(--duration-normal) var(--ease-out), opacity var(--duration-normal) var(--ease-out), background-color var(--duration-normal) var(--ease-out), border-color var(--duration-normal) var(--ease-out), color var(--duration-normal) var(--ease-out), box-shadow var(--duration-normal) var(--ease-out); }
.av-sheet--desktop.is-open { transform: translate(-50%, -50%) scale(1); }
.av-scan-placeholder { display: grid; place-items: center; width: 148px; height: 148px; margin: 4px auto 16px; border-radius: var(--radius-md); border: 1px dashed var(--color-border-strong); background: var(--color-surface-raised); color: var(--color-text-muted); font: 500 11px/1.4 var(--font-mono); text-align: center; }
.av-choice-list { display: grid; gap: 8px; }
.av-choice { display: flex; align-items: center; gap: 12px; padding: 12px 14px; border: 1px solid var(--color-border-default); border-radius: var(--radius-md); background: var(--color-surface-raised); cursor: pointer; transition: border-color var(--duration-normal) var(--ease-out), background-color var(--duration-normal) var(--ease-out), color var(--duration-normal) var(--ease-out), box-shadow var(--duration-normal) var(--ease-out); }
.av-choice:hover { border-color: color-mix(in srgb, var(--color-fx-hover) 42%, var(--color-border-default)); box-shadow: 0 0 24px -16px var(--color-fx-hover); }
.av-choice input { accent-color: var(--color-fx-hover); width: 18px; height: 18px; flex: none; }
.av-choice strong { display: block; font-size: var(--text-sm); font-weight: 600; }
.av-choice span { display: block; margin-top: 2px; color: var(--color-text-muted); font-size: 12px; }
.av-choice > span { min-width: 0; overflow-wrap: anywhere; }
.av-choice strong { overflow-wrap: anywhere; }

/* ---------- Skeleton / empty / state cards ---------- */
.av-skeleton { display: grid; gap: 10px; }
.av-skeleton span { display: block; height: 14px; border-radius: 999px; background: linear-gradient(90deg, var(--color-surface-raised), color-mix(in srgb, var(--color-fx-loading) 24%, var(--color-surface-raised)), var(--color-surface-raised)); background-size: 200% 100%; animation: av-shimmer 1.6s linear infinite; }
.av-skeleton span:nth-child(1) { width: 42%; }
.av-skeleton span:nth-child(2) { width: 78%; }
.av-skeleton span:nth-child(3) { width: 58%; }
@keyframes av-shimmer { to { background-position: -200% 0; } }
.av-state-card { display: grid; justify-items: center; gap: 10px; padding: 32px 20px; text-align: center; border: 1px dashed var(--color-border-strong); border-radius: var(--radius-lg); color: var(--color-text-muted); }
.av-state-card .av-icon { width: 28px; height: 28px; color: var(--color-text-muted); }
.av-state-card strong { color: var(--color-text-primary); font-family: var(--font-display); font-size: 18px; font-weight: 600; }
.av-state-card p { max-width: 44ch; font-size: var(--text-sm); }

/* ---------- Smooth theme changes and LK motion ---------- */
.av-badge, .av-notice, .av-tab__count, .av-theme-switch, .av-theme-switch button,
.av-brand__mark, .av-avatar, .lk-sidebar, .lk-topbar, .lk-profile, .lk-sidebar__balance,
.lk-api, .lk-server-row, .lk-event, .lk-bottom-nav, .lk-bottom-nav a, .av-detail-grid div {
  transition: background-color var(--duration-normal) var(--ease-out),
    border-color var(--duration-normal) var(--ease-out),
    color var(--duration-normal) var(--ease-out),
    box-shadow var(--duration-normal) var(--ease-out);
}
.av-detail-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; margin: 4px 0 16px; }
.av-detail-grid > div { min-width: 0; padding: 12px 14px; border: 1px solid var(--color-border-subtle); border-radius: var(--radius-md); background: var(--color-surface-raised); }
.av-detail-grid span { display: block; margin-bottom: 4px; font-size: 12px; color: var(--color-text-muted); overflow-wrap: anywhere; }
.av-detail-grid strong { display: block; font-size: var(--text-sm); font-weight: 500; color: var(--color-text-primary); overflow-wrap: anywhere; }
.av-sheet .av-theme-switch { display: flex; width: 100%; }
.av-sheet .av-theme-switch button { flex: 1; min-height: 40px; }
.av-sheet .lk-profile { background: color-mix(in srgb, var(--color-surface-raised) 65%, transparent); }
[data-pay-status]:not([hidden]) { animation: av-enter-up 240ms var(--ease-standard) both; }
.av-tab__count { transition: background-color var(--duration-normal) var(--ease-out), color var(--duration-normal) var(--ease-out); }

@keyframes av-enter-up {
  from { opacity: 0; transform: translateY(10px); }
  to { opacity: 1; transform: translateY(0); }
}
.lk-feed > *, .lk-rail > * { animation: av-enter-up 480ms var(--ease-standard) both; }
.lk-feed > *:nth-child(1) { animation-delay: 30ms; }
.lk-feed > *:nth-child(2) { animation-delay: 90ms; }
.lk-feed > *:nth-child(3) { animation-delay: 150ms; }
.lk-rail > *:nth-child(1) { animation-delay: 120ms; }
.lk-rail > *:nth-child(2) { animation-delay: 180ms; }
.lk-rail > *:nth-child(3) { animation-delay: 240ms; }

/* ==========================================================================
   Responsive
   ========================================================================== */
@media (max-width: 1199px) {
  .lk-grid { grid-template-columns: minmax(0, 640px); justify-content: center; }
  .lk-rail { position: static; grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .lk-rail .av-card:first-child { grid-column: 1 / -1; }
}
@media (max-width: 1023px) {
  .lk-shell { grid-template-columns: minmax(0, 1fr); }
  .lk-sidebar { display: none; }
  .lk-content { padding: 0 24px 96px; }
  .lk-topbar { margin: 0 -24px 20px; padding: 0 24px; }
  .lk-topbar__brand { display: inline-flex; }
  .lk-topbar__title { display: none; }
}
@media (max-width: 767px) {
  .lk-content { padding: 0 16px calc(84px + var(--safe-area-bottom)); }
  .lk-topbar { margin: 0 -16px 16px; padding: 0 16px; }
  .lk-grid { grid-template-columns: minmax(0, 1fr); gap: 16px; }
  .lk-rail { grid-template-columns: 1fr; }
  .lk-rail .av-card:first-child { grid-column: auto; }
  .lk-greeting { display: block; padding-top: 0; }
  .lk-greeting h1 { font-size: 32px; }
  .lk-hero { padding: 20px; }
  .av-key-card { padding: 16px; }
  .av-key-card__meta { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .av-key-card__meta > div:last-child { grid-column: 1 / -1; }
  .av-key-card__actions .av-btn--ghost { margin-left: 0; }
  .lk-keys { display: flex; overflow-x: auto; scroll-snap-type: x mandatory; gap: 12px; margin: 0 -16px; padding: 0 16px 10px; scrollbar-width: none; }
  .lk-keys::-webkit-scrollbar { display: none; }
  .lk-keys .av-key-card { flex: 0 0 min(86vw, 340px); scroll-snap-align: start; }
  .lk-keys .av-key-card[hidden] { display: none; }

  .lk-bottom-nav {
    display: flex; align-items: stretch; justify-content: space-around; gap: 2px;
    position: fixed; left: 0; right: 0; bottom: 0; z-index: var(--z-sticky);
    min-height: calc(var(--bottom-tab-height) + var(--safe-area-bottom)); padding: 6px 8px calc(6px + var(--safe-area-bottom));
    background: var(--color-glass-bg); border-top: 1px solid var(--color-glass-border); backdrop-filter: blur(20px);
  }
  .lk-bottom-nav a { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 4px; min-height: 44px; padding: 4px; border-radius: var(--radius-sm); color: var(--color-text-muted); text-decoration: none; font-size: 10px; font-weight: 500; }
  .lk-bottom-nav a[aria-current="page"] { color: var(--color-text-primary); }
  .lk-bottom-nav a[aria-current="page"] .av-icon { color: var(--color-fx-hover); }
  .lk-bottom-nav .lk-bottom-nav__primary { color: var(--color-action-on-primary); }
  .lk-bottom-nav .lk-bottom-nav__primary .lk-bottom-nav__plus { display: grid; place-items: center; width: 38px; height: 38px; margin-top: -18px; border-radius: 50%; background: var(--color-action-primary); color: var(--color-action-on-primary); box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--color-fx-hover) 45%, transparent), var(--shadow-md); }
  .lk-bottom-nav .lk-bottom-nav__primary span:last-child { color: var(--color-text-primary); }
  .av-sheet { width: 100%; max-width: none; padding: 20px 20px calc(20px + var(--safe-area-bottom)); }
  .av-sheet--desktop { top: auto; bottom: 0; border-radius: var(--radius-xl) var(--radius-xl) 0 0; border-bottom: 0; transform: translate(-50%, 18px); }
  .av-sheet--desktop.is-open { transform: translate(-50%, 0); }
  .av-sheet__handle { display: block; }
  .lk-topbar__actions .av-avatar { width: 36px; height: 36px; font-size: 14px; }
  .lk-api { padding: 0 10px; }
}
@media (max-width: 389px) {
  .lk-topbar__actions { gap: 6px; }
  .lk-api span:last-child { display: none; }
  .lk-bottom-nav a { font-size: 9px; }
  .av-segmented button { padding: 0 11px; }
  .av-detail-grid { grid-template-columns: minmax(0, 1fr); }
}
@media (prefers-reduced-motion: reduce) {
  *, *::before, *::after { animation-duration: .01ms !important; animation-iteration-count: 1 !important; transition-duration: .01ms !important; scroll-behavior: auto !important; }
  .lk-ambient { animation: none; }
  .lk-feed > *, .lk-rail > * { animation: none; }
  .av-nav-svg .ni-fill, .av-nav-svg .ni-cut { transition: none !important; }
  .av-nav-svg.is-activated { animation: none !important; }
  .av-btn--priority::before,
  .av-btn--priority::after { animation: none !important; }
}

```

## Full source: `design-system/components/admin.css`

```css
@import url("ui-kit.css");

/* ==========================================================================
   Avari Cluster — Admin contour
   Shared primitives come from ui-kit.css; admin shell and patterns live here.
   ========================================================================== */

[hidden] { display: none !important; }
.ad-drawer-open { overflow: hidden; }
.av-sheet--wide { width: min(720px, calc(100% - 24px)); }

/* ---------- Admin shell ---------- */
.ad-shell {
  display: grid;
  grid-template-columns: var(--shell-sidebar-width) minmax(0, 1fr);
  min-height: 100dvh;
}

.ad-sidebar {
  position: sticky; top: 0; z-index: var(--z-sticky);
  height: 100dvh; overflow-y: auto;
  display: flex; flex-direction: column; gap: var(--space-5);
  padding: var(--space-5) var(--space-3);
  background: var(--color-bg-subtle);
  border-right: 1px solid var(--color-border-subtle);
  transition: background-color var(--duration-normal) var(--ease-out),
    border-color var(--duration-normal) var(--ease-out),
    color var(--duration-normal) var(--ease-out),
    box-shadow var(--duration-normal) var(--ease-out),
    transform var(--duration-slow) var(--ease-standard);
}
.ad-sidebar__brand { padding: 0 8px; }
.ad-sidebar__group { display: grid; gap: 8px; min-height: 0; }
.ad-nav-group__label {
  padding: 0 12px;
  color: var(--color-text-muted);
  font: 500 10px/1.3 var(--font-mono);
  letter-spacing: var(--tracking-wide);
  text-transform: uppercase;
}
.ad-nav { width: 100%; }
.ad-nav .av-nav__item { position: relative; }
.ad-nav__label { flex: 1 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.av-nav__item > * { min-width: 0; }
.ad-nav .av-nav__item { max-width: 100%; }
.ad-sidebar__spacer { flex: 1 1 auto; min-height: 8px; }
.ad-sidebar__footer { display: grid; gap: 10px; padding: 0 4px; }
.ad-sidebar__footer .av-theme-switch { width: 100%; }
.ad-sidebar__footer .av-theme-switch button { flex: 1; }
.ad-sidebar__meta {
  color: var(--color-text-muted);
  font: 500 10px/1.4 var(--font-mono);
  letter-spacing: .04em;
  text-align: center;
  text-transform: uppercase;
}

.ad-sidebar-backdrop {
  position: fixed; inset: 0; z-index: var(--z-overlay);
  background: var(--color-overlay-backdrop);
  opacity: 0; visibility: hidden;
  transition: opacity var(--duration-normal) var(--ease-out);
}
.ad-sidebar-backdrop.is-open { opacity: 1; visibility: visible; }

.ad-main { min-width: 0; display: flex; flex-direction: column; }
.ad-topbar {
  position: sticky; top: 0; z-index: var(--z-sticky);
  min-height: var(--shell-topbar-height);
  display: flex; align-items: center;
  background: var(--color-glass-bg);
  border-bottom: 1px solid var(--color-glass-border);
  backdrop-filter: blur(18px);
  transition: background-color var(--duration-normal) var(--ease-out),
    border-color var(--duration-normal) var(--ease-out),
    color var(--duration-normal) var(--ease-out);
}
.ad-topbar__inner {
  width: 100%; max-width: 1440px; min-height: var(--shell-topbar-height);
  margin: 0 auto; padding: 0 var(--space-8);
  display: flex; align-items: center; gap: var(--space-3); min-width: 0;
}
.ad-menu-btn { display: none; }
.ad-topbar__title {
  flex: 0 1 auto; min-width: 0;
  color: var(--color-text-secondary); font-size: var(--text-sm); font-weight: 500;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.ad-topbar__title strong { color: var(--color-text-primary); font-weight: 600; }
.ad-topbar__spacer { flex: 1 1 auto; min-width: 0; }
.ad-topbar__actions { display: flex; align-items: center; gap: var(--space-2); min-width: 0; }

.ad-api {
  display: inline-flex; align-items: center; gap: 6px;
  min-width: 0; min-height: 44px; padding: 0 10px;
  border: 1px solid var(--color-border-subtle); border-radius: var(--radius-full);
  background: color-mix(in srgb, var(--color-surface-default) 65%, transparent);
  color: var(--color-text-secondary);
  transition: background-color var(--duration-normal) var(--ease-out),
    border-color var(--duration-normal) var(--ease-out),
    color var(--duration-normal) var(--ease-out);
}
.ad-api__dot {
  width: 8px; height: 8px; border-radius: 50%; flex: none;
  background: var(--color-status-success);
  box-shadow: 0 0 0 3px var(--color-status-success-soft);
}
.ad-api__select {
  appearance: none; border: 0; background: transparent; padding: 0;
  color: var(--color-text-secondary); font-size: 12px; font-weight: 500; line-height: 1.2;
  max-width: 132px; min-width: 0; cursor: pointer; text-overflow: ellipsis;
}
.ad-api__select option { background: var(--color-surface-overlay); color: var(--color-text-primary); }
.ad-api__select:focus-visible { outline: 2px solid var(--color-focus-ring); outline-offset: 3px; border-radius: 4px; }
.ad-api__status { color: var(--color-text-muted); font-size: 11px; line-height: 1.2; white-space: nowrap; }
.ad-api__short { display: none; color: var(--color-text-secondary); font-size: 12px; font-weight: 500; line-height: 1; }

.ad-search { position: relative; flex: 0 1 220px; min-width: 140px; }
.ad-search .av-icon {
  position: absolute; left: 13px; top: 50%; transform: translateY(-50%);
  color: var(--color-text-muted); pointer-events: none;
}
.ad-search .av-input {
  min-height: 44px; padding: 10px 48px 10px 38px;
  border-radius: var(--radius-full); font-size: 13px;
  background: color-mix(in srgb, var(--color-surface-default) 70%, transparent);
}
.ad-search__clear {
  position: absolute; right: 0; top: 50%; transform: translateY(-50%);
  width: 44px; height: 44px; display: grid; place-items: center;
  border: 0; border-radius: 50%; background: transparent; color: var(--color-text-muted);
  cursor: pointer;
}
.ad-search__clear:hover { color: var(--color-text-primary); background: var(--color-surface-hover); }
.ad-mobile-search { display: none; }

.ad-icon-btn { position: relative; }
.ad-count {
  position: absolute; top: 1px; right: 1px; min-width: 18px; height: 18px; padding: 0 4px;
  display: grid; place-items: center; border-radius: var(--radius-full);
  background: var(--color-fx-attention); color: var(--color-on-fx);
  box-shadow: 0 0 0 2px var(--color-bg-subtle);
  font: 600 10px/1 var(--font-mono);
}

.ad-admin {
  display: inline-flex; align-items: center; gap: 8px;
  min-width: 0; min-height: 44px; padding: 4px 10px 4px 4px;
  border: 1px solid transparent; border-radius: var(--radius-full);
  background: transparent; color: var(--color-text-secondary); cursor: pointer;
  transition: background-color var(--duration-normal) var(--ease-out),
    border-color var(--duration-normal) var(--ease-out),
    color var(--duration-normal) var(--ease-out);
}
.ad-admin:hover { background: var(--color-surface-hover); color: var(--color-text-primary); }
.ad-admin .av-avatar { width: 32px; height: 32px; font-size: 12px; }
.ad-admin__name {
  max-width: 110px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  font-size: 13px; font-weight: 500;
}

.ad-content { padding: 24px var(--space-8) 64px; }
.ad-content__inner { width: 100%; max-width: 1440px; margin: 0 auto; }
.ad-panel { min-width: 0; animation: ad-panel-in var(--duration-slow) var(--ease-standard) both; }
.ad-panel h1:focus { outline: none; }
@keyframes ad-panel-in {
  from { opacity: 0; transform: translateY(8px); }
  to { opacity: 1; transform: translateY(0); }
}

/* ---------- Page headings / helpers ---------- */
.ad-page-head {
  display: flex; align-items: flex-end; justify-content: space-between;
  gap: var(--space-5); flex-wrap: wrap; margin-bottom: var(--space-6);
}
.ad-page-head > div:first-child { flex: 1 1 420px; min-width: 0; }
.ad-page-head h1 {
  margin-top: 8px;
  font-size: clamp(28px, 3vw, 36px); line-height: 1.08; letter-spacing: var(--tracking-tight);
  overflow-wrap: anywhere;
}
.ad-page-head p { margin-top: 8px; max-width: 76ch; color: var(--color-text-muted); font-size: var(--text-sm); overflow-wrap: anywhere; }
.ad-page-head__actions { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; min-width: 0; }
.ad-section-head {
  display: flex; align-items: flex-end; justify-content: space-between;
  gap: var(--space-4); flex-wrap: wrap; margin: var(--space-7) 0 var(--space-4);
}
.ad-section-head:first-child { margin-top: 0; }
.ad-section-head h2 { font-size: 22px; line-height: 1.18; letter-spacing: var(--tracking-heading); overflow-wrap: anywhere; }
.ad-section-head p { margin-top: 6px; max-width: 72ch; color: var(--color-text-muted); font-size: var(--text-sm); overflow-wrap: anywhere; }
.ad-section-head__actions { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.ad-toolbar { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; min-width: 0; }
.ad-sync { display: inline-flex; align-items: center; gap: 8px; color: var(--color-text-muted); font-size: 12px; line-height: 1.4; }
.ad-sync__dot { width: 7px; height: 7px; border-radius: 50%; flex: none; background: var(--color-status-success); box-shadow: 0 0 0 3px var(--color-status-success-soft); }
.ad-sync__dot--warning { background: var(--color-status-warning); box-shadow: 0 0 0 3px var(--color-status-warning-soft); }
.ad-grid-2 { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-4); }
.ad-grid-3 { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: var(--space-4); }
.ad-grid-2 > *, .ad-grid-3 > * { min-width: 0; }
.ad-divider { height: 1px; background: var(--color-border-subtle); margin: 4px 0; }
.ad-result-notice { margin-bottom: var(--space-4); }
.ad-result-notice:focus { outline: none; }

/* ---------- Monitoring zones ---------- */
.av-zone {
  position: relative; min-width: 0;
  border: 1px solid var(--color-border-default);
  border-left: 3px solid var(--zone-color);
  border-radius: var(--radius-lg);
  background: var(--color-surface-default);
  overflow: hidden;
  transition: background-color var(--duration-normal) var(--ease-out), border-color var(--duration-normal) var(--ease-out);
}
.av-zone + .av-zone { margin-top: 12px; }
.av-zone--critical { --zone-color: var(--color-monitoring-critical); --zone-soft: var(--color-monitoring-critical-soft); }
.av-zone--warning { --zone-color: var(--color-monitoring-warning); --zone-soft: var(--color-monitoring-warning-soft); }
.av-zone--healthy { --zone-color: var(--color-monitoring-healthy); --zone-soft: var(--color-monitoring-healthy-soft); }
.av-zone summary {
  list-style: none; cursor: pointer;
  display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 12px 16px;
  padding: 16px 20px;
  background: linear-gradient(180deg, color-mix(in srgb, var(--zone-color) 10%, var(--color-surface-default)), color-mix(in srgb, var(--zone-color) 4%, var(--color-surface-default)));
  transition: background-color var(--duration-normal) var(--ease-out);
}
.av-zone summary::-webkit-details-marker { display: none; }
.av-zone summary:focus-visible { outline-offset: -3px; border-radius: var(--radius-lg); }
.av-zone__title {
  display: flex; align-items: center; flex-wrap: wrap; gap: 10px 12px; min-width: 0;
  font-family: var(--font-display); font-size: 16px; font-weight: 600; line-height: 1.3;
  overflow-wrap: anywhere;
}
.av-zone__head-right { display: flex; align-items: center; gap: 12px; margin-left: auto; min-width: 0; }
.av-zone__meta { color: var(--color-text-secondary); font-size: 13px; line-height: 1.35; overflow-wrap: anywhere; }
.av-zone__chevron {
  width: 9px; height: 9px; flex: none;
  border-right: 1.6px solid var(--zone-color); border-bottom: 1.6px solid var(--zone-color);
  transform: rotate(45deg) translateY(-2px);
  transition: transform var(--duration-slow) var(--ease-standard);
}
.av-zone[open] .av-zone__chevron { transform: rotate(-135deg) translateY(-2px); }
.av-zone__body {
  padding: 16px 20px 20px; display: grid; gap: 12px;
  background: linear-gradient(180deg, color-mix(in srgb, var(--zone-color) 4%, var(--color-surface-default)), var(--color-surface-default) 78px);
}
.av-zone__body > * { min-width: 0; }

/* ---------- Issue card ---------- */
.ad-issue {
  min-width: 0; display: grid; gap: 14px; padding: 18px;
  border: 1px solid var(--color-border-default); border-radius: var(--radius-md);
  background: var(--color-surface-raised);
  transition: background-color var(--duration-normal) var(--ease-out),
    border-color var(--duration-normal) var(--ease-out),
    color var(--duration-normal) var(--ease-out),
    box-shadow var(--duration-normal) var(--ease-out);
}
.ad-issue__head {
  display: flex; align-items: flex-start; justify-content: space-between;
  flex-wrap: wrap; gap: 10px 14px; min-width: 0;
}
.ad-issue__identity { display: flex; align-items: flex-start; gap: 12px; min-width: 0; flex: 1 1 250px; }
.ad-issue__icon {
  width: 40px; height: 40px; flex: none; display: grid; place-items: center;
  border-radius: 12px; color: var(--zone-color);
  background: color-mix(in srgb, var(--zone-color) 15%, transparent);
  border: 1px solid color-mix(in srgb, var(--zone-color) 28%, transparent);
}
.ad-issue__identity > div { min-width: 0; }
.ad-issue__title {
  font-family: var(--font-display); font-size: 17px; font-weight: 600; line-height: 1.25;
  letter-spacing: -.01em; overflow-wrap: anywhere;
}
.ad-issue__consequence { margin-top: 4px; color: var(--color-text-secondary); font-size: var(--text-sm); line-height: 1.45; overflow-wrap: anywhere; }
.ad-issue__meta {
  display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px 16px;
  margin: 0; padding-top: 12px; border-top: 1px solid var(--color-border-subtle);
}
.ad-issue__meta > div { min-width: 0; }
.ad-issue__meta dt {
  margin: 0; color: var(--color-text-muted);
  font: 500 10px/1.35 var(--font-mono); letter-spacing: .04em; text-transform: uppercase;
  overflow-wrap: anywhere;
}
.ad-issue__meta dd { margin: 3px 0 0; color: var(--color-text-secondary); font-size: 13px; line-height: 1.4; overflow-wrap: anywhere; }
.ad-issue__actions { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; min-width: 0; }
.ad-issue__note { color: var(--color-text-muted); font-size: 12px; line-height: 1.4; overflow-wrap: anywhere; }
.ad-issue__confirmed { margin: 0; }

/* ---------- Healthy rows / compact lists ---------- */
.ad-health-list { display: grid; gap: 10px; }
.ad-health-row {
  display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap;
  gap: 10px 14px; min-width: 0; padding: 12px 14px;
  border: 1px solid var(--color-border-subtle); border-radius: var(--radius-md);
  background: var(--color-surface-raised);
  transition: background-color var(--duration-normal) var(--ease-out),
    border-color var(--duration-normal) var(--ease-out),
    color var(--duration-normal) var(--ease-out),
    box-shadow var(--duration-normal) var(--ease-out);
}
.ad-health-row:hover { border-color: color-mix(in srgb, var(--color-monitoring-healthy) 32%, var(--color-border-default)); box-shadow: 0 0 26px -18px var(--color-monitoring-healthy); }
.ad-health-row__main { display: flex; align-items: center; gap: 10px; min-width: 0; flex: 1 1 220px; }
.ad-health-row__text { min-width: 0; }
.ad-health-row__name { display: block; font-size: var(--text-sm); font-weight: 600; color: var(--color-text-primary); overflow-wrap: anywhere; }
.ad-health-row__meta { display: block; margin-top: 2px; color: var(--color-text-muted); font-size: 12px; line-height: 1.4; overflow-wrap: anywhere; }
.ad-health-row__side { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; min-width: 0; }

/* ---------- Tables ---------- */
.ad-table-wrap {
  width: 100%; min-width: 0; overflow-x: auto;
  border: 1px solid var(--color-border-default); border-radius: var(--radius-md);
  background: var(--color-surface-default);
  overscroll-behavior-x: contain;
}
.ad-table-wrap:focus-visible { outline: 2px solid var(--color-focus-ring); outline-offset: 2px; }
.ad-table { width: 100%; border-collapse: collapse; font-size: 13px; }
.ad-table th {
  min-height: var(--table-header-height); padding: 11px 14px; text-align: left;
  color: var(--color-text-muted); font: 600 11px/1.3 var(--font-mono);
  letter-spacing: .04em; text-transform: uppercase;
  background: color-mix(in srgb, var(--color-surface-raised) 70%, var(--color-surface-default));
  border-bottom: 1px solid var(--color-border-subtle);
  white-space: nowrap;
}
.ad-table td {
  padding: 12px 14px; vertical-align: top;
  color: var(--color-text-secondary); line-height: 1.4;
  border-bottom: 1px solid var(--color-border-subtle);
  overflow-wrap: anywhere;
}
.ad-table tbody tr { transition: background-color var(--duration-normal) var(--ease-out); }
.ad-table tbody tr:hover { background: var(--color-surface-hover); }
.ad-table tbody tr:last-child td { border-bottom: 0; }
.ad-table strong { color: var(--color-text-primary); font-weight: 600; }
.ad-table .ad-mono { color: var(--color-text-secondary); font: 400 12px/1.45 var(--font-mono); }
.ad-table .ad-num { text-align: right; font-variant-numeric: tabular-nums; white-space: nowrap; }
.ad-table .ad-cell-actions { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.ad-table td .av-badge + .av-badge { margin-left: 4px; }
.ad-table__hint { color: var(--color-text-muted); font-size: 12px; line-height: 1.4; overflow-wrap: anywhere; }
.ad-table__user { display: grid; gap: 2px; min-width: 0; }
.ad-table__user strong { overflow-wrap: anywhere; }
.ad-table__user span { color: var(--color-text-muted); font-size: 12px; overflow-wrap: anywhere; }

/* ---------- Role matrix ---------- */
.ad-matrix-panel { display: grid; gap: 14px; min-width: 0; }
.ad-matrix__toolbar {
  display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap;
  gap: 12px; min-width: 0;
}
.ad-matrix__actions { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.ad-matrix__status { min-height: 20px; color: var(--color-text-muted); font-size: 13px; line-height: 1.45; overflow-wrap: anywhere; }
.ad-matrix__legend { display: flex; align-items: center; flex-wrap: wrap; gap: 8px 16px; color: var(--color-text-muted); font-size: 12px; line-height: 1.4; }
.ad-matrix__legend span { display: inline-flex; align-items: center; gap: 6px; }
.ad-matrix__legend b { color: var(--color-status-success); font-weight: 600; }
.ad-matrix__legend i { color: var(--color-text-disabled); font-style: normal; font-weight: 600; }
.ad-matrix__scroll {
  width: 100%; max-width: 100%; overflow-x: auto;
  border: 1px solid var(--color-border-default); border-radius: var(--radius-md);
  background: var(--color-surface-default);
  overscroll-behavior-x: contain;
}
.ad-matrix__scroll:focus-visible { outline: 2px solid var(--color-focus-ring); outline-offset: 2px; }
.ad-matrix { width: 100%; min-width: 760px; border-collapse: collapse; font-size: 13px; }
.ad-matrix th, .ad-matrix td {
  padding: 12px 14px; text-align: left; vertical-align: middle;
  border-bottom: 1px solid var(--color-border-subtle);
}
.ad-matrix thead th {
  vertical-align: bottom;
  color: var(--color-text-muted); font: 600 11px/1.35 var(--font-mono);
  letter-spacing: .04em; text-transform: uppercase;
  background: color-mix(in srgb, var(--color-surface-raised) 70%, var(--color-surface-default));
  white-space: normal; overflow-wrap: anywhere;
}
.ad-matrix th:not(:first-child), .ad-matrix td:not(:first-child) { text-align: center; }
.ad-matrix tbody th { min-width: 152px; color: var(--color-text-primary); font-weight: 600; }
.ad-matrix tbody tr:last-child th, .ad-matrix tbody tr:last-child td { border-bottom: 0; }
.ad-matrix__role { display: grid; gap: 2px; }
.ad-matrix__role small { color: var(--color-text-muted); font-weight: 400; font-size: 11px; line-height: 1.35; overflow-wrap: anywhere; }
.ad-matrix__server { display: grid; justify-items: center; gap: 3px; min-width: 92px; }
.ad-matrix__server small { color: var(--color-text-muted); font: 500 10px/1.35 var(--font-mono); letter-spacing: 0; text-transform: none; overflow-wrap: anywhere; }
.ad-matrix__server small.is-free { color: var(--color-status-success); }
.ad-matrix__cell { position: relative; display: inline-grid; place-items: center; width: 40px; height: 40px; vertical-align: middle; }
.ad-matrix__check { position: absolute; inset: 0; width: 100%; height: 100%; margin: 0; opacity: 0; cursor: default; }
.ad-matrix__ui {
  width: 24px; height: 24px; display: grid; place-items: center;
  border: 1px solid transparent; border-radius: 7px;
  transition: background-color var(--duration-normal) var(--ease-out),
    border-color var(--duration-normal) var(--ease-out),
    box-shadow var(--duration-normal) var(--ease-out);
}
.ad-matrix__ui::before { content: "—"; color: var(--color-text-disabled); font-size: 13px; font-weight: 600; line-height: 1; }
.ad-matrix__check:checked + .ad-matrix__ui::before { content: "✓"; color: var(--color-status-success); font-size: 16px; }
.ad-matrix.is-editing .ad-matrix__check:not(:disabled) { cursor: pointer; }
.ad-matrix.is-editing .ad-matrix__check:not(:disabled) + .ad-matrix__ui { border-color: var(--color-border-strong); background: var(--color-surface-input); }
.ad-matrix.is-editing .ad-matrix__check:not(:disabled):not(:checked) + .ad-matrix__ui::before { content: ""; }
.ad-matrix.is-editing .ad-matrix__check:not(:disabled):checked + .ad-matrix__ui { border-color: var(--color-status-success); background: var(--color-status-success-soft); }
.ad-matrix.is-editing .ad-matrix__check:not(:disabled):hover + .ad-matrix__ui { border-color: var(--color-fx-hover); box-shadow: 0 0 0 3px color-mix(in srgb, var(--color-fx-hover) 14%, transparent), 0 0 20px -10px var(--color-fx-hover); }
.ad-matrix__check:focus-visible + .ad-matrix__ui { outline: 2px solid var(--color-focus-ring); outline-offset: 2px; }
.ad-matrix__locked-note { display: block; margin-top: 2px; color: var(--color-text-muted); font: 400 10px/1.35 var(--font-mono); overflow-wrap: anywhere; }

/* ---------- Requests / payments / history ---------- */
.ad-card-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 290px), 1fr)); gap: var(--space-3); }
.ad-request {
  min-width: 0; display: grid; gap: 14px; padding: 18px;
  border: 1px solid var(--color-border-default); border-radius: var(--radius-md);
  background: var(--color-surface-default);
  transition: background-color var(--duration-normal) var(--ease-out),
    border-color var(--duration-normal) var(--ease-out),
    color var(--duration-normal) var(--ease-out),
    box-shadow var(--duration-normal) var(--ease-out);
}
.ad-request:hover { border-color: color-mix(in srgb, var(--color-fx-hover) 36%, var(--color-border-default)); box-shadow: 0 0 28px -18px var(--color-fx-hover); }
.ad-request__head { display: flex; align-items: flex-start; justify-content: space-between; flex-wrap: wrap; gap: 10px 12px; min-width: 0; }
.ad-request__user { display: flex; align-items: center; gap: 12px; min-width: 0; flex: 1 1 180px; }
.ad-request__user > div { min-width: 0; }
.ad-request__name { font-family: var(--font-display); font-size: 17px; font-weight: 600; line-height: 1.25; overflow-wrap: anywhere; }
.ad-request__meta { margin-top: 3px; color: var(--color-text-muted); font-size: 13px; line-height: 1.4; overflow-wrap: anywhere; }
.ad-request__info { display: grid; gap: 4px; margin: 0; color: var(--color-text-muted); font-size: 12px; line-height: 1.45; }
.ad-request__info div { display: flex; flex-wrap: wrap; gap: 4px 8px; min-width: 0; }
.ad-request__info dt { color: var(--color-text-muted); }
.ad-request__info dd { margin: 0; color: var(--color-text-secondary); overflow-wrap: anywhere; }
.ad-request__actions { display: flex; flex-wrap: wrap; gap: 8px; }

.ad-history-list { display: grid; gap: 2px; min-width: 0; }
.ad-history-row {
  display: flex; align-items: flex-start; justify-content: space-between; flex-wrap: wrap;
  gap: 6px 12px; min-width: 0; padding: 10px 0;
  border-top: 1px solid var(--color-border-subtle); font-size: 13px; line-height: 1.4;
}
.ad-history-row:first-child { border-top: 0; padding-top: 0; }
.ad-history-row__main { display: flex; align-items: flex-start; gap: 8px; min-width: 0; flex: 1 1 210px; color: var(--color-text-secondary); overflow-wrap: anywhere; }
.ad-history-row__meta { color: var(--color-text-muted); font: 400 11px/1.45 var(--font-mono); overflow-wrap: anywhere; }
.ad-history-row__dot { width: 7px; height: 7px; border-radius: 50%; margin-top: 5px; flex: none; background: var(--color-fx-hover); }
.ad-history-row__dot--success { background: var(--color-status-success); }
.ad-history-row__dot--warning { background: var(--color-status-warning); }
.ad-history-row__dot--neutral { background: var(--color-status-neutral); }

.ad-payment-list { display: grid; gap: 10px; }
.ad-payment {
  display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap;
  gap: 10px 14px; min-width: 0; padding: 14px 16px;
  border: 1px solid var(--color-border-subtle); border-radius: var(--radius-md);
  background: var(--color-surface-raised);
}
.ad-payment__main { display: flex; align-items: center; gap: 12px; min-width: 0; flex: 1 1 220px; }
.ad-payment__text { min-width: 0; }
.ad-payment__name { display: block; color: var(--color-text-primary); font-size: var(--text-sm); font-weight: 600; overflow-wrap: anywhere; }
.ad-payment__meta { display: block; margin-top: 2px; color: var(--color-text-muted); font-size: 12px; line-height: 1.4; overflow-wrap: anywhere; }
.ad-payment__side { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; min-width: 0; }
.ad-empty-inline { padding: 16px; border: 1px dashed var(--color-border-strong); border-radius: var(--radius-md); color: var(--color-text-muted); font-size: var(--text-sm); line-height: 1.45; overflow-wrap: anywhere; }

/* ---------- Billing / stats ---------- */
.ad-stat { padding: 18px; display: grid; gap: 8px; align-content: start; min-width: 0; }
.ad-stat__label {
  color: var(--color-text-muted); font: 500 10px/1.35 var(--font-mono);
  letter-spacing: .05em; text-transform: uppercase; overflow-wrap: anywhere;
}
.ad-stat__value {
  font-family: var(--font-display); font-size: 26px; font-weight: 600; line-height: 1.05;
  letter-spacing: -.03em; overflow-wrap: anywhere;
}
.ad-stat__meta { color: var(--color-text-muted); font-size: 13px; line-height: 1.45; overflow-wrap: anywhere; }
.ad-billing-stack { display: grid; gap: 12px; min-width: 0; }
.ad-billing-formula {
  display: inline-flex; align-items: center; gap: 6px; flex-wrap: wrap;
  color: var(--color-text-secondary); font: 400 12px/1.45 var(--font-mono);
  padding: 6px 10px; border: 1px solid var(--color-border-subtle); border-radius: var(--radius-sm);
  background: var(--color-surface-raised); overflow-wrap: anywhere;
}
.ad-billing-stack .av-progress-stack { height: 10px; }
.ad-billing-stack .av-legend { gap: 6px 12px; }
.ad-disabled-preview { color: var(--color-text-muted); }

/* ---------- Confirmation content / settings ---------- */
.ad-confirm-target {
  display: grid; gap: 4px; padding: 12px 14px; min-width: 0;
  border: 1px solid var(--color-border-subtle); border-radius: var(--radius-md);
  background: var(--color-surface-raised);
}
.ad-confirm-target span { color: var(--color-text-muted); font-size: 12px; line-height: 1.4; }
.ad-confirm-target strong { color: var(--color-text-primary); font-size: var(--text-sm); font-weight: 600; overflow-wrap: anywhere; }
.ad-confirm-list { display: grid; gap: 6px; margin: 10px 0 0; padding: 0; list-style: none; }
.ad-confirm-list li {
  padding: 8px 10px; border: 1px solid var(--color-border-subtle); border-radius: var(--radius-xs);
  background: var(--color-surface-default); color: var(--color-text-secondary);
  font-size: 13px; line-height: 1.4; overflow-wrap: anywhere;
}
.ad-role-help { min-height: 20px; }
.ad-settings-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-4); }
.ad-settings-grid > * { min-width: 0; }
.ad-settings-grid .av-stack > * { min-width: 0; }
.ad-card-grid > * { min-width: 0; }
.ad-sheet .av-theme-switch { display: flex; width: 100%; }
.ad-sheet .av-theme-switch button { flex: 1; min-height: 40px; }
.ad-sheet .av-stack { min-width: 0; }
.ad-sheet .av-field { min-width: 0; }
.ad-sheet__note { color: var(--color-text-muted); font-size: 13px; line-height: 1.45; overflow-wrap: anywhere; }

/* ---------- Search sheet ---------- */
.ad-search-sheet__input { margin-bottom: 12px; }
.ad-search-results { display: grid; gap: 8px; }
.ad-search-result {
  display: flex; align-items: flex-start; justify-content: space-between; gap: 12px;
  padding: 12px 14px; border: 1px solid var(--color-border-default); border-radius: var(--radius-md);
  background: var(--color-surface-raised); color: var(--color-text-primary); text-decoration: none;
  transition: border-color var(--duration-normal) var(--ease-out),
    background-color var(--duration-normal) var(--ease-out),
    box-shadow var(--duration-normal) var(--ease-out);
}
.ad-search-result:hover { border-color: color-mix(in srgb, var(--color-fx-hover) 42%, var(--color-border-default)); box-shadow: 0 0 24px -16px var(--color-fx-hover); }
.ad-search-result strong { display: block; font-size: var(--text-sm); font-weight: 600; overflow-wrap: anywhere; }
.ad-search-result span { display: block; margin-top: 2px; color: var(--color-text-muted); font-size: 12px; line-height: 1.4; overflow-wrap: anywhere; }
.ad-search-result small { flex: none; color: var(--color-text-muted); font: 500 10px/1.4 var(--font-mono); text-transform: uppercase; letter-spacing: .04em; }
.ad-search-empty { margin-top: 4px; }

/* ---------- Responsive ---------- */
@media (max-width: 1279px) {
  .ad-content { padding: 24px var(--space-6) 48px; }
  .ad-topbar__inner { padding: 0 var(--space-6); }
}

@media (min-width: 1024px) and (max-width: 1279px) {
  .ad-shell { grid-template-columns: var(--shell-sidebar-collapsed-width) minmax(0, 1fr); }
  .ad-sidebar { padding: 20px 10px; align-items: center; gap: 16px; }
  .ad-sidebar__brand { padding: 0; justify-content: center; }
  .ad-sidebar__brand > span:last-child,
  .ad-nav-group__label,
  .ad-nav__label,
  .ad-sidebar__footer,
  .ad-sidebar__meta { display: none; }
  .ad-sidebar__group { width: 100%; }
  .ad-nav .av-nav__item { justify-content: center; padding: 0; gap: 0; }
  .ad-nav .av-nav__item .av-nav__badge {
    position: absolute; top: 0; right: 0; min-width: 18px; height: 18px;
    padding: 0 4px; font-size: 10px;
  }
  .ad-api__status { display: none; }
}

@media (max-width: 1023px) {
  .ad-shell { grid-template-columns: minmax(0, 1fr); }
  .ad-sidebar {
    position: fixed; top: 0; left: 0; bottom: 0; z-index: 45;
    width: min(286px, 86vw); height: 100dvh;
    padding: var(--space-5) var(--space-4);
    background: var(--color-bg-subtle);
    box-shadow: none;
    transform: translateX(-105%); visibility: hidden;
  }
  .ad-sidebar.is-open { transform: translateX(0); visibility: visible; box-shadow: var(--shadow-lg); }
  .ad-menu-btn { display: inline-flex; }
  .ad-topbar__inner { padding: 0 var(--space-6); }
  .ad-content { padding: 20px var(--space-6) 48px; }
  .ad-search { display: none; }
  .ad-mobile-search { display: inline-flex; }
  .ad-admin { width: 44px; padding: 4px; justify-content: center; }
  .ad-admin__name { display: none; }
  .ad-api__status { display: none; }
  .ad-grid-3 { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}

@media (max-width: 767px) {
  .ad-topbar__inner { padding: 0 var(--space-4); gap: 6px; }
  .ad-topbar__actions { gap: 4px; }
  .ad-topbar__title { display: none; }
  .ad-api { position: relative; min-width: 44px; justify-content: center; padding: 0 8px; gap: 5px; }
  .ad-api__short { display: inline; }
  .ad-api__select { position: absolute; inset: 0; width: 100%; height: 100%; max-width: none; opacity: 0; }
  .ad-content { padding: 16px var(--space-4) 40px; }
  .ad-page-head { align-items: flex-start; margin-bottom: var(--space-5); }
  .ad-page-head h1 { font-size: 28px; }
  .ad-page-head__actions { width: 100%; }
  .ad-page-head__actions > .av-btn { flex: 1 1 auto; }
  .av-zone summary { padding: 14px 16px; align-items: flex-start; }
  .av-zone__head-right { margin-left: 0; width: 100%; justify-content: space-between; }
  .av-zone__body { padding: 12px 14px 16px; }
  .ad-issue { padding: 14px; }
  .ad-issue__meta { grid-template-columns: 1fr; gap: 8px; }
  .ad-issue__actions > .av-btn { flex: 1 1 auto; }
  .ad-health-row { align-items: flex-start; }
  .ad-health-row__side { width: 100%; justify-content: space-between; }
  .ad-grid-2, .ad-grid-3, .ad-settings-grid { grid-template-columns: 1fr; }
  .ad-matrix__toolbar { align-items: flex-start; }
  .ad-matrix__actions { width: 100%; }
  .ad-matrix__actions .av-btn { flex: 1 1 auto; }
  .ad-request__actions > .av-btn { flex: 1 1 auto; }
  .ad-payment__side { width: 100%; }
  .ad-payment__side > .av-btn { flex: 1 1 auto; }
  .ad-stat { padding: 16px; }
  .ad-stat__value { font-size: 24px; }
  .av-zone__meta { font-size: 12px; }

  /* Tables become labelled records */
  .ad-table--stack { min-width: 0; }
  .ad-table--stack thead {
    position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px;
    overflow: hidden; clip: rect(0, 0, 0, 0); white-space: nowrap; border: 0;
  }
  .ad-table--stack, .ad-table--stack tbody, .ad-table--stack tr, .ad-table--stack td { display: block; width: 100%; }
  .ad-table--stack tbody tr { padding: 12px 14px; border-bottom: 1px solid var(--color-border-subtle); }
  .ad-table--stack tbody tr:last-child { border-bottom: 0; }
  .ad-table--stack tbody tr:hover { background: transparent; }
  .ad-table--stack td {
    display: grid; grid-template-columns: minmax(92px, 34%) minmax(0, 1fr);
    gap: 10px; padding: 6px 0; border: 0; text-align: left;
  }
  .ad-table--stack td::before {
    content: attr(data-label);
    color: var(--color-text-muted); font: 600 10px/1.45 var(--font-mono);
    letter-spacing: .04em; text-transform: uppercase; overflow-wrap: anywhere;
  }
  .ad-table--stack td[data-label=""] { display: block; }
  .ad-table--stack td[data-label=""]::before { display: none; }
  .ad-table--stack td.ad-cell-actions { display: flex; flex-wrap: wrap; gap: 8px; padding-top: 8px; }
  .ad-table--stack td.ad-cell-actions::before { display: none; }
  .ad-table--stack .ad-num { text-align: left; white-space: normal; }
}

@media (max-width: 389px) {
  .ad-topbar__inner { gap: 4px; }
  .ad-topbar__actions { gap: 2px; }
  .ad-api { padding: 0 6px; }
  .ad-page-head h1 { font-size: 26px; }
  .av-zone summary { padding: 14px; }
  .av-zone__body { padding: 12px; }
}

@media (prefers-reduced-motion: reduce) {
  .ad-panel { animation: none; }
}

```

## Full source: `design-system/components/ui-kit.js`

```javascript
(function () {
  'use strict';

  var THEME_KEY = 'avari-theme';
  var root = document.documentElement;
  var reduceMotion = !!(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches);

  /* Theme switch */
  var themeButtons = Array.prototype.slice.call(document.querySelectorAll('[data-set-theme]'));
  function applyTheme(theme, persist) {
    if (['dark', 'light', 'fantasy'].indexOf(theme) === -1) return;
    root.dataset.theme = theme;
    themeButtons.forEach(function (button) {
      button.setAttribute('aria-pressed', String(button.dataset.setTheme === theme));
    });
    if (persist) {
      try { localStorage.setItem(THEME_KEY, theme); } catch (error) {}
    }
  }
  themeButtons.forEach(function (button) {
    button.addEventListener('click', function () { applyTheme(button.dataset.setTheme, true); });
  });
  try {
    var savedTheme = localStorage.getItem(THEME_KEY);
    if (savedTheme) applyTheme(savedTheme, false);
  } catch (error) {}
  try { localStorage.removeItem('avari-accent'); } catch (error) {}

  /* Key filters (personal cabinet) */
  var keyTabs = document.querySelector('[data-key-tabs]');
  if (keyTabs) {
    var keyButtons = Array.prototype.slice.call(keyTabs.querySelectorAll('[data-key-filter]'));
    var keyCards = Array.prototype.slice.call(document.querySelectorAll('[data-key-state]'));
    var keyEmpty = document.querySelector('[data-key-empty]');
    var keyIndicator = keyTabs.querySelector('.av-tabs__indicator');

    function moveIndicator() {
      if (!keyIndicator) return;
      var active = keyTabs.querySelector('[data-key-filter][aria-selected="true"]');
      if (!active) return;
      keyIndicator.style.width = active.offsetWidth + 'px';
      keyIndicator.style.transform = 'translateX(' + active.offsetLeft + 'px)';
      keyIndicator.classList.add('is-ready');
    }

    function applyFilter(filter, animate) {
      var beforeRects = new Map();
      if (animate && !reduceMotion) {
        keyCards.forEach(function (card) {
          if (!card.hidden) beforeRects.set(card, card.getBoundingClientRect());
        });
      }
      var visible = 0;
      keyButtons.forEach(function (button) {
        var active = button.dataset.keyFilter === filter;
        button.setAttribute('aria-selected', String(active));
        button.tabIndex = active ? 0 : -1;
        if (button.id) {
          var panel = document.getElementById(button.getAttribute('aria-controls'));
          if (panel) panel.setAttribute('aria-labelledby', button.id);
        }
      });
      keyCards.forEach(function (card) {
        var show = filter === 'all' || card.dataset.keyState === filter;
        card.hidden = !show;
        if (show) visible += 1;
      });
      if (keyEmpty) keyEmpty.hidden = visible !== 0;
      moveIndicator();

      if (animate && !reduceMotion) {
        keyCards.forEach(function (card) {
          if (card.hidden) return;
          var oldRect = beforeRects.get(card);
          if (oldRect) {
            var newRect = card.getBoundingClientRect();
            var dx = oldRect.left - newRect.left;
            var dy = oldRect.top - newRect.top;
            if (Math.abs(dx) > 0.5 || Math.abs(dy) > 0.5) {
              card.animate([
                { transform: 'translate(' + dx + 'px, ' + dy + 'px)' },
                { transform: 'translate(0, 0)' }
              ], { duration: 320, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' });
            }
          } else {
            card.animate([
              { opacity: 0, transform: 'translateY(8px)' },
              { opacity: 1, transform: 'translateY(0)' }
            ], { duration: 320, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' });
          }
        });
      }
    }

    function filterKeys(filter, animate) {
      applyFilter(filter, animate !== false);
    }

    keyTabs.addEventListener('click', function (event) {
      var button = event.target.closest('[data-key-filter]');
      if (button) filterKeys(button.dataset.keyFilter, true);
    });
    keyTabs.addEventListener('keydown', function (event) {
      if (['ArrowLeft', 'ArrowRight', 'Home', 'End'].indexOf(event.key) === -1) return;
      var current = keyButtons.findIndex(function (button) { return button.getAttribute('aria-selected') === 'true'; });
      if (current < 0) current = 0;
      var next = current;
      if (event.key === 'ArrowLeft') next = (current - 1 + keyButtons.length) % keyButtons.length;
      if (event.key === 'ArrowRight') next = (current + 1) % keyButtons.length;
      if (event.key === 'Home') next = 0;
      if (event.key === 'End') next = keyButtons.length - 1;
      event.preventDefault();
      keyButtons[next].focus();
      filterKeys(keyButtons[next].dataset.keyFilter, true);
    });

    applyFilter('all', false);
    window.addEventListener('resize', moveIndicator);
    if (document.fonts && document.fonts.ready) {
      document.fonts.ready.then(moveIndicator);
    }
  }

  /* Active connections hero slider (personal cabinet) */
  var hero = document.querySelector('[data-hero]');
  if (hero) {
    var heroTrack = hero.querySelector('[data-hero-track]');
    var heroSlides = Array.prototype.slice.call(hero.querySelectorAll('[data-hero-slide]'));
    var heroPrev = hero.querySelector('[data-hero-prev]');
    var heroNext = hero.querySelector('[data-hero-next]');
    var heroDotsWrap = hero.querySelector('[data-hero-dots]');
    var heroCount = hero.querySelector('[data-hero-count]');
    var heroFooter = hero.querySelector('.lk-hero__footer');
    var heroLive = hero.querySelector('[data-hero-live]');
    var heroIndex = 0;

    if (heroTrack && heroSlides.length) {
      if (heroSlides.length <= 1) {
        if (heroPrev) heroPrev.hidden = true;
        if (heroNext) heroNext.hidden = true;
        if (heroFooter) heroFooter.hidden = true;
      } else {
        if (heroDotsWrap) {
          var existingDots = heroDotsWrap.querySelectorAll('.lk-hero__dot');
          if (existingDots.length !== heroSlides.length) {
            heroDotsWrap.innerHTML = '';
            heroSlides.forEach(function () {
              var dot = document.createElement('span');
              dot.className = 'lk-hero__dot';
              heroDotsWrap.appendChild(dot);
            });
          }
        }
      }

      var heroDots = Array.prototype.slice.call(hero.querySelectorAll('.lk-hero__dot'));

      var setHeroSlide = function (nextIndex, announce) {
        var total = heroSlides.length;
        if (!total) return;
        heroIndex = ((nextIndex % total) + total) % total;
        heroTrack.style.transform = 'translate3d(' + (-heroIndex * 100) + '%, 0, 0)';
        heroSlides.forEach(function (slide, index) {
          var active = index === heroIndex;
          if (active) {
            slide.removeAttribute('inert');
            slide.inert = false;
            slide.removeAttribute('aria-hidden');
          } else {
            slide.setAttribute('inert', '');
            slide.inert = true;
            slide.setAttribute('aria-hidden', 'true');
          }
        });
        heroDots.forEach(function (dot, index) {
          dot.classList.toggle('is-active', index === heroIndex);
        });
        if (heroCount) heroCount.textContent = (heroIndex + 1) + ' / ' + total;
        var activeSlide = heroSlides[heroIndex];
        var activeTitle = activeSlide ? activeSlide.querySelector('.lk-hero__title') : null;
        if (activeTitle && activeTitle.id) hero.setAttribute('aria-labelledby', activeTitle.id);
        if (announce && heroLive) {
          var name = activeSlide && activeSlide.dataset ? activeSlide.dataset.keyName : '';
          heroLive.textContent = 'Подключение ' + (heroIndex + 1) + ' из ' + total + (name ? ': ' + name : '');
        }
      };

      var goHero = function (delta) {
        setHeroSlide(heroIndex + delta, true);
      };

      if (heroPrev) heroPrev.addEventListener('click', function () { goHero(-1); });
      if (heroNext) heroNext.addEventListener('click', function () { goHero(1); });
      [heroPrev, heroNext].forEach(function (button) {
        if (!button) return;
        button.addEventListener('keydown', function (event) {
          if (event.key === 'ArrowLeft') {
            event.preventDefault();
            goHero(-1);
          } else if (event.key === 'ArrowRight') {
            event.preventDefault();
            goHero(1);
          }
        });
      });

      var heroTouchX = null;
      var heroTouchY = null;
      heroTrack.addEventListener('touchstart', function (event) {
        if (event.touches.length !== 1) {
          heroTouchX = null;
          heroTouchY = null;
          return;
        }
        heroTouchX = event.touches[0].clientX;
        heroTouchY = event.touches[0].clientY;
      }, { passive: true });
      heroTrack.addEventListener('touchend', function (event) {
        if (heroTouchX === null) return;
        var touch = event.changedTouches && event.changedTouches[0];
        var dx = touch ? touch.clientX - heroTouchX : 0;
        var dy = touch ? touch.clientY - heroTouchY : 0;
        heroTouchX = null;
        heroTouchY = null;
        if (Math.abs(dx) < 40 || Math.abs(dx) < Math.abs(dy) * 1.4) return;
        goHero(dx < 0 ? 1 : -1);
      }, { passive: true });

      setHeroSlide(0, false);
    }
  }

  /* Segmented controls (demo) */
  Array.prototype.forEach.call(document.querySelectorAll('[data-segmented]'), function (group) {
    group.addEventListener('click', function (event) {
      var button = event.target.closest('button');
      if (!button || !group.contains(button)) return;
      Array.prototype.forEach.call(group.querySelectorAll('button'), function (item) {
        item.setAttribute('aria-pressed', String(item === button));
      });
    });
  });

  /* Sheets / modals */
  var lastTrigger = null;
  var scrollLocked = false;
  var previousBodyPaddingRight = '';

  function getSheet(id) { return document.getElementById(id); }

  function lockScroll() {
    if (scrollLocked) return;
    var scrollbar = window.innerWidth - document.documentElement.clientWidth;
    previousBodyPaddingRight = document.body.style.paddingRight;
    if (scrollbar > 0) document.body.style.paddingRight = scrollbar + 'px';
    document.body.style.overflow = 'hidden';
    scrollLocked = true;
  }

  function unlockScroll() {
    if (!scrollLocked) return;
    document.body.style.overflow = '';
    document.body.style.paddingRight = previousBodyPaddingRight;
    scrollLocked = false;
  }

  function fillSheet(sheet, trigger) {
    var card = trigger && trigger.closest ? trigger.closest('[data-key-state], [data-key-slide]') : null;
    if (!card) return;
    var name = card.dataset.keyName || '';
    var protocol = card.dataset.keyProtocol || '';
    var server = card.dataset.keyServer || '';
    var traffic = card.dataset.keyTraffic || '';
    var activity = card.dataset.keyActivity || '';
    var status = card.dataset.keyStatus || '';

    if (sheet.id === 'config-sheet') {
      var configSub = sheet.querySelector('[data-config-target]');
      if (configSub) configSub.textContent = [name, protocol, server].filter(Boolean).join(' · ');
      var copyButton = sheet.querySelector('[data-config-copy]');
      if (copyButton) {
        copyButton.dataset.copy = 'avari://demo/profile/' + (name || 'key').toLowerCase().replace(/\s+/g, '-');
      }
    }

    if (sheet.id === 'pending-sheet') {
      var pendingSub = sheet.querySelector('[data-pending-target]');
      if (pendingSub) pendingSub.textContent = [name, protocol].filter(Boolean).join(' · ');
    }

    if (sheet.id === 'details-sheet') {
      var title = sheet.querySelector('[data-details-title]');
      var sub = sheet.querySelector('[data-details-sub]');
      if (title) title.textContent = name;
      if (sub) sub.textContent = protocol;
      var fields = { server: server, traffic: traffic, activity: activity, status: status };
      Object.keys(fields).forEach(function (key) {
        var field = sheet.querySelector('[data-detail="' + key + '"]');
        if (field) field.textContent = fields[key] || '—';
      });
    }
  }

  function closeSheet(sheet) {
    if (!sheet) return;
    sheet.classList.remove('is-open');
    sheet.setAttribute('aria-hidden', 'true');
    var overlay = document.getElementById(sheet.dataset.overlay || 'sheet-overlay');
    if (overlay) overlay.classList.remove('is-open');
    unlockScroll();
    if (lastTrigger && typeof lastTrigger.focus === 'function') lastTrigger.focus();
    lastTrigger = null;
  }

  function openSheet(sheet, trigger) {
    if (!sheet) return;
    var existing = document.querySelector('.av-sheet.is-open');
    if (existing && existing !== sheet) {
      existing.classList.remove('is-open');
      existing.setAttribute('aria-hidden', 'true');
      if (!lastTrigger) lastTrigger = trigger || document.activeElement;
    } else if (!existing) {
      lastTrigger = trigger || document.activeElement;
    }
    fillSheet(sheet, trigger);
    sheet.classList.add('is-open');
    sheet.setAttribute('aria-hidden', 'false');
    var overlay = document.getElementById(sheet.dataset.overlay || 'sheet-overlay');
    if (overlay) overlay.classList.add('is-open');
    lockScroll();
    var preferred = sheet.querySelector('[data-autofocus]');
    var fallback = sheet.querySelector('button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])');
    var focusable = preferred || fallback;
    if (focusable) window.setTimeout(function () { focusable.focus(); }, 80);
  }

  Array.prototype.forEach.call(document.querySelectorAll('[data-sheet-open]'), function (trigger) {
    trigger.addEventListener('click', function (event) {
      var sheet = getSheet(trigger.dataset.sheetOpen);
      if (!sheet) return;
      event.preventDefault();
      openSheet(sheet, trigger);
    });
  });
  Array.prototype.forEach.call(document.querySelectorAll('[data-sheet-close]'), function (button) {
    button.addEventListener('click', function () { closeSheet(button.closest('.av-sheet')); });
  });
  Array.prototype.forEach.call(document.querySelectorAll('.av-overlay'), function (overlay) {
    overlay.addEventListener('click', function () {
      var sheet = document.querySelector('.av-sheet.is-open');
      if (sheet && (sheet.dataset.overlay || 'sheet-overlay') === overlay.id) closeSheet(sheet);
    });
  });
  document.addEventListener('keydown', function (event) {
    var sheet = document.querySelector('.av-sheet.is-open');
    if (!sheet) return;
    if (event.key === 'Escape') {
      closeSheet(sheet);
      return;
    }
    if (event.key !== 'Tab') return;
    var focusables = Array.prototype.slice.call(sheet.querySelectorAll('button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])')).filter(function (el) {
      return el.offsetParent !== null || el === document.activeElement;
    });
    if (!focusables.length) return;
    var first = focusables[0];
    var last = focusables[focusables.length - 1];
    var active = document.activeElement;
    if (event.shiftKey && (active === first || !sheet.contains(active))) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && (active === last || !sheet.contains(active))) {
      event.preventDefault();
      first.focus();
    }
  });

  /* Animated menu icons: trace on hover, fill + pop on active change */
  var SVG_NS = 'http://www.w3.org/2000/svg';
  var TRACE_DURATION = 750;
  var TRACE_STAGGER = 90;
  var navIconUid = 0;

  function traceLayer(markup) {
    return markup.replace(/^<(\w+)/, '<$1 class="ni-stroke ni-cut" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"');
  }

  function shapeIconSpec(shapes, strokes) {
    return function (id) {
      var mask = '<mask id="' + id + '-m" maskUnits="userSpaceOnUse" x="-2" y="-2" width="28" height="28">'
        + '<g fill="#fff" stroke="none">' + shapes.join('') + '</g>'
        + '<g fill="none" stroke="#000" stroke-linecap="round" stroke-linejoin="round" stroke-width="2.4">' + strokes.join('') + '</g>'
        + '</mask>';
      var filter = '<filter id="' + id + '-g" x="-2" y="-2" width="5" height="5" filterUnits="objectBoundingBox"><feGaussianBlur stdDeviation="1.1" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>';
      return '<defs>' + mask + filter + '</defs>'
        + '<g class="ni-fill" mask="url(#' + id + '-m)"><g fill="currentColor" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round">' + shapes.join('') + '</g></g>'
        + shapes.concat(strokes).map(traceLayer).join('')
        + '<circle class="ni-tip" r="1.35" cx="0" cy="0" filter="url(#' + id + '-g)"/>';
    };
  }

  var NAV_ICON_SPECS = {
    home: function (id) {
      var shape = 'M4 10.6 12 3.6l8 7v9.1a1.8 1.8 0 0 1-1.8 1.8H5.8A1.8 1.8 0 0 1 4 19.7z';
      var door = 'M9.7 21.5v-5.2a2.3 2.3 0 0 1 4.6 0v5.2';
      return '<defs>'
        + '<mask id="' + id + '-m" maskUnits="userSpaceOnUse" x="-2" y="-2" width="28" height="28">'
        + '<path d="' + shape + '" fill="#fff"/>'
        + '<path d="' + door + '" fill="none" stroke="#000" stroke-linecap="round" stroke-linejoin="round" stroke-width="2.6"/>'
        + '</mask>'
        + '<filter id="' + id + '-g" x="-2" y="-2" width="5" height="5" filterUnits="objectBoundingBox"><feGaussianBlur stdDeviation="1.1" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>'
        + '</defs>'
        + '<g class="ni-fill" mask="url(#' + id + '-m)"><path d="' + shape + '" fill="currentColor" stroke="currentColor" stroke-linejoin="round" stroke-width="1.9"/></g>'
        + '<path class="ni-stroke ni-cut" d="' + shape + '" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/>'
        + '<path class="ni-stroke ni-cut" d="' + door + '" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/>'
        + '<circle class="ni-tip" r="1.35" cx="0" cy="0" filter="url(#' + id + '-g)"/>';
    },
    key: function (id) {
      var shaft = 'M11.7 11.7 19.8 19.8';
      var tooth1 = 'M15.4 15.4l2-2';
      var tooth2 = 'M17.8 17.8l2-2';
      return '<defs>'
        + '<mask id="' + id + '-m" maskUnits="userSpaceOnUse" x="-2" y="-2" width="28" height="28">'
        + '<circle cx="8.5" cy="8.5" r="4.5" fill="#fff"/>'
        + '<path d="' + shaft + '" fill="none" stroke="#fff" stroke-width="3.2" stroke-linecap="round"/>'
        + '<path d="' + tooth1 + '" fill="none" stroke="#fff" stroke-width="1.9" stroke-linecap="round"/>'
        + '<path d="' + tooth2 + '" fill="none" stroke="#fff" stroke-width="1.9" stroke-linecap="round"/>'
        + '<circle cx="8.5" cy="8.5" r="1.9" fill="#000"/>'
        + '</mask>'
        + '<filter id="' + id + '-g" x="-2" y="-2" width="5" height="5" filterUnits="objectBoundingBox"><feGaussianBlur stdDeviation="1.1" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>'
        + '</defs>'
        + '<g class="ni-fill" mask="url(#' + id + '-m)">'
        + '<circle cx="8.5" cy="8.5" r="4.5" fill="currentColor"/>'
        + '<path d="' + shaft + '" fill="none" stroke="currentColor" stroke-width="3.2" stroke-linecap="round"/>'
        + '<path d="' + tooth1 + '" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<path d="' + tooth2 + '" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '</g>'
        + '<circle class="ni-stroke ni-cut" cx="8.5" cy="8.5" r="4.5" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9"/>'
        + '<circle class="ni-stroke ni-cut" cx="8.5" cy="8.5" r="1.9" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9"/>'
        + '<path class="ni-stroke ni-cut" d="' + shaft + '" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<path class="ni-stroke ni-cut" d="' + tooth1 + '" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<path class="ni-stroke ni-cut" d="' + tooth2 + '" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<circle class="ni-tip" r="1.35" cx="0" cy="0" filter="url(#' + id + '-g)"/>';
    },
    plus: function (id) {
      return '<defs><filter id="' + id + '-g" x="-2" y="-2" width="5" height="5" filterUnits="objectBoundingBox"><feGaussianBlur stdDeviation="1.1" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter></defs>'
        + '<path class="ni-stroke" d="M12 5v14" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<path class="ni-stroke" d="M5 12h14" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<circle class="ni-tip" r="1.35" cx="0" cy="0" filter="url(#' + id + '-g)"/>';
    },
    wallet: function (id) {
      var body = 'M4 7a2 2 0 0 1 2-2h11a2 2 0 0 1 2 2v1h-2.5a2.5 2.5 0 0 0 0 5H19v3a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2z';
      var pocket = 'M19 8v5h-2.5a2.5 2.5 0 0 1 0-5H19';
      return '<defs>'
        + '<mask id="' + id + '-m" maskUnits="userSpaceOnUse" x="-2" y="-2" width="28" height="28">'
        + '<path d="' + body + '" fill="#fff"/>'
        + '<path d="' + pocket + '" fill="none" stroke="#000" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/>'
        + '</mask>'
        + '<filter id="' + id + '-g" x="-2" y="-2" width="5" height="5" filterUnits="objectBoundingBox"><feGaussianBlur stdDeviation="1.1" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>'
        + '</defs>'
        + '<g class="ni-fill" mask="url(#' + id + '-m)"><path d="' + body + '" fill="currentColor" stroke="currentColor" stroke-linejoin="round" stroke-width="1.9"/></g>'
        + '<path class="ni-stroke ni-cut" d="' + body + '" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/>'
        + '<path class="ni-stroke ni-cut" d="' + pocket + '" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/>'
        + '<circle class="ni-tip" r="1.35" cx="0" cy="0" filter="url(#' + id + '-g)"/>';
    },
    sliders: function (id) {
      return '<defs><filter id="' + id + '-g" x="-2" y="-2" width="5" height="5" filterUnits="objectBoundingBox"><feGaussianBlur stdDeviation="1.1" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter></defs>'
        + '<path class="ni-stroke" d="M4 6h16" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<path class="ni-stroke" d="M4 12h16" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<path class="ni-stroke" d="M4 18h16" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<circle class="ni-stroke" cx="9" cy="6" r="2.2" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9"/>'
        + '<circle class="ni-stroke" cx="15" cy="12" r="2.2" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9"/>'
        + '<circle class="ni-stroke" cx="7" cy="18" r="2.2" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9"/>'
        + '<circle class="ni-tip" r="1.35" cx="0" cy="0" filter="url(#' + id + '-g)"/>';
    },
    monitor: shapeIconSpec(
      ['<rect x="3.5" y="4.5" width="17" height="11.5" rx="2.2"/>'],
      ['<path d="M6.5 10.5h3l1.5-3 2.5 6 1.5-3h2.5"/>', '<path d="M9 20h6"/>', '<path d="M12 16v4"/>']
    ),
    inbox: shapeIconSpec(
      ['<path d="M5.2 5.5h13.6A1.7 1.7 0 0 1 20.5 7.2v9.6a1.7 1.7 0 0 1-1.7 1.7H5.2a1.7 1.7 0 0 1-1.7-1.7V7.2a1.7 1.7 0 0 1 1.7-1.7z"/>'],
      ['<path d="M3.5 12.6h4.7l1.3 2.3h5l1.3-2.3h4.7"/>']
    ),
    users: shapeIconSpec(
      ['<circle cx="9" cy="8" r="3.2"/>', '<path d="M3.5 19.5c.7-3.2 2.8-5 5.5-5s4.8 1.8 5.5 5z"/>', '<circle cx="17" cy="9" r="2.4"/>'],
      ['<path d="M16.2 14.7c2.3.2 3.8 1.7 4.3 4.2"/>']
    ),
    roles: shapeIconSpec(
      ['<path d="M12 3 5 6v5.2c0 4.4 2.9 7.3 7 9.8 4.1-2.5 7-5.4 7-9.8V6z"/>'],
      ['<path d="m9 12 2 2 4-4"/>']
    ),
    nodes: shapeIconSpec(
      ['<rect x="4" y="4" width="16" height="6" rx="1.6"/>', '<rect x="4" y="14" width="16" height="6" rx="1.6"/>'],
      ['<path d="M7.2 7h.01"/>', '<path d="M11 7h5"/>', '<path d="M7.2 17h.01"/>', '<path d="M11 17h5"/>']
    ),
    route: shapeIconSpec(
      ['<circle cx="5.5" cy="18" r="2.6"/>', '<circle cx="12" cy="6" r="2.6"/>', '<circle cx="18.5" cy="18" r="2.6"/>'],
      ['<path d="M7.4 16 10.2 8.2"/>', '<path d="M13.8 8.2 16.6 16"/>']
    )
  };

  function traceEase(t) {
    var u = t;
    for (var i = 0; i < 6; i++) {
      var x = ((1.9 * u - 2.85) * u + 1.95) * u - t;
      var dx = (5.7 * u - 5.7) * u + 1.95;
      if (Math.abs(x) < 1e-5 || !dx) break;
      u -= x / dx;
    }
    u = Math.max(0, Math.min(1, u));
    return u * u * (3 - 2 * u);
  }

  function stopTrace(svg) {
    if (!svg) return;
    cancelAnimationFrame(svg._avRaf || 0);
    svg._avRaf = 0;
    (svg._avAnims || []).forEach(function (anim) {
      try { anim.cancel(); } catch (error) {}
    });
    svg._avAnims = [];
    var tip = svg.querySelector('.ni-tip');
    if (tip) tip.style.opacity = '0';
  }

  function runTrace(svg) {
    if (!svg || reduceMotion || !svg.animate) return;
    var strokes = Array.prototype.slice.call(svg.querySelectorAll('.ni-stroke'));
    if (!strokes.length) return;
    stopTrace(svg);
    var anims = [];
    strokes.forEach(function (stroke, index) {
      try {
        anims.push(stroke.animate([
          { strokeDashoffset: 1 },
          { strokeDashoffset: 0 }
        ], {
          duration: TRACE_DURATION,
          delay: index * TRACE_STAGGER,
          easing: 'cubic-bezier(0.65, 0, 0.35, 1)',
          fill: 'backwards'
        }));
      } catch (error) {}
    });
    try {
      anims.push(svg.animate([
        { transform: 'rotate(-6deg)' },
        { transform: 'rotate(0deg)' }
      ], { duration: TRACE_DURATION, easing: 'ease-out' }));
    } catch (error) {}
    svg._avAnims = anims;

    var tip = svg.querySelector('.ni-tip');
    var first = svg.querySelector('.ni-stroke');
    if (!tip || !first) return;
    var length = 0;
    try { length = first.getTotalLength(); } catch (error) { length = 0; }
    if (!length) { tip.style.opacity = '0'; return; }
    var start = performance.now();
    tip.style.opacity = '0';
    var step = function (now) {
      var t = Math.min(1, (now - start) / TRACE_DURATION);
      try {
        var point = first.getPointAtLength(traceEase(t) * length);
        tip.setAttribute('cx', String(point.x));
        tip.setAttribute('cy', String(point.y));
      } catch (error) {}
      tip.style.opacity = String(t < 0.08 ? t / 0.08 : t > 0.85 ? Math.max(0, (1 - t) / 0.15) : 1);
      if (t < 1) {
        svg._avRaf = requestAnimationFrame(step);
      } else {
        tip.style.opacity = '0';
        svg._avRaf = 0;
      }
    };
    svg._avRaf = requestAnimationFrame(step);
  }

  function startHold(svg, trace) {
    if (!svg || reduceMotion) return;
    var count = svg.querySelectorAll('.ni-stroke').length;
    var total = TRACE_DURATION + count * TRACE_STAGGER;
    svg.setAttribute('data-hold', '1');
    svg.style.setProperty('--ni-delay', '0s');
    if (trace) runTrace(svg);
    if (svg._holdTimer) window.clearTimeout(svg._holdTimer);
    svg._holdTimer = window.setTimeout(function () {
      svg._holdTimer = null;
      svg.removeAttribute('data-hold');
    }, total);
  }

  function setSvgActive(svg, active, animate) {
    var was = svg.classList.contains('is-active');
    if (active) {
      if (!was) {
        if (animate && !reduceMotion) {
          startHold(svg, true);
          svg.classList.add('is-active');
          svg.classList.remove('is-activated');
          void svg.getBoundingClientRect();
          svg.classList.add('is-activated');
          window.setTimeout(function () { svg.classList.remove('is-activated'); }, 540);
        } else {
          svg.classList.add('is-active');
          svg.removeAttribute('data-hold');
        }
      }
    } else if (was || svg.hasAttribute('data-hold')) {
      svg.classList.remove('is-active', 'is-activated');
      if (svg._holdTimer) {
        window.clearTimeout(svg._holdTimer);
        svg._holdTimer = null;
      }
      svg.removeAttribute('data-hold');
      svg.style.setProperty('--ni-delay', '0s');
      stopTrace(svg);
    }
  }

  function syncActiveIcons(animate) {
    Array.prototype.forEach.call(document.querySelectorAll('.av-nav-svg'), function (svg) {
      var link = svg.closest ? svg.closest('a, button') : null;
      var active = !!(link && link.getAttribute('aria-current') === 'page');
      setSvgActive(svg, active, animate);
    });
  }

  function buildNavIcons() {
    Array.prototype.forEach.call(document.querySelectorAll('[data-nav-icon]'), function (slot) {
      var name = slot.getAttribute('data-nav-icon');
      var spec = NAV_ICON_SPECS[name] || NAV_ICON_SPECS.home;
      var id = 'av-ni-' + name + '-' + (++navIconUid);
      var svg = document.createElementNS(SVG_NS, 'svg');
      svg.setAttribute('class', 'av-nav-svg');
      svg.setAttribute('viewBox', '0 0 24 24');
      svg.setAttribute('width', '22');
      svg.setAttribute('height', '22');
      svg.setAttribute('aria-hidden', 'true');
      svg.setAttribute('focusable', 'false');
      svg.innerHTML = spec(id);
      slot.appendChild(svg);
      var target = svg.closest('a, button') || slot;
      target.addEventListener('pointerenter', function (event) {
        if (event.pointerType !== 'mouse') return;
        runTrace(svg);
      });
    });
  }

  buildNavIcons();
  syncActiveIcons(false);

  /* Active section in sidebar / bottom nav */
  Array.prototype.forEach.call(document.querySelectorAll('.av-nav a[href^="#"], .lk-bottom-nav a[href^="#"]'), function (link) {
    link.addEventListener('click', function () {
      if (link.hasAttribute('data-sheet-open')) return;
      var href = link.getAttribute('href');
      if (href.length > 1 && !document.querySelector(href)) return;
      Array.prototype.forEach.call(document.querySelectorAll('.av-nav a[href], .lk-bottom-nav a[href]'), function (item) {
        if (item.hasAttribute('data-sheet-open')) return;
        if (item.getAttribute('href') === href) item.setAttribute('aria-current', 'page');
        else item.removeAttribute('aria-current');
      });
      syncActiveIcons(true);
    });
  });

  /* Demo payment form */
  Array.prototype.forEach.call(document.querySelectorAll('[data-pay-form]'), function (form) {
    form.addEventListener('submit', function (event) {
      event.preventDefault();
      var status = form.querySelector('[data-pay-status]');
      if (status) {
        status.hidden = false;
        status.textContent = 'Заявка отправлена на проверку. Сумма появится на балансе после одобрения администратора.';
      }
      var submit = form.querySelector('button[type="submit"]');
      if (submit) {
        submit.disabled = true;
        submit.textContent = 'На проверке';
      }
    });
  });

  /* Copy demo */
  Array.prototype.forEach.call(document.querySelectorAll('[data-copy]'), function (button) {
    button.addEventListener('click', function () {
      var text = button.dataset.copy || '';
      var label = button.querySelector('[data-copy-label]');
      var original = label ? label.textContent : button.textContent;
      function done() {
        if (label) label.textContent = 'Скопировано';
        else button.textContent = 'Скопировано';
        window.setTimeout(function () {
          if (label) label.textContent = original;
          else button.textContent = original;
        }, 1600);
      }
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text).then(done).catch(function () {});
      } else {
        done();
      }
    });
  });

  window.AvariUI = {
    openSheet: openSheet,
    closeSheet: closeSheet,
    syncActiveIcons: syncActiveIcons
  };
})();

```

## Full source: `design-system/components/admin.js`

```javascript
(function () {
  'use strict';

  var ui = window.AvariUI || {};
  var reduceMotion = !!(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches);

  function qs(selector, root) { return (root || document).querySelector(selector); }
  function qsa(selector, root) { return Array.prototype.slice.call((root || document).querySelectorAll(selector)); }
  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = text;
    return node;
  }
  function setText(root, selector, text) {
    var node = root ? qs(selector, root) : null;
    if (node) node.textContent = text;
    return node;
  }
  function focusNode(node) {
    if (!node || typeof node.focus !== 'function') return;
    try { node.focus({ preventScroll: true }); } catch (error) { node.focus(); }
  }
  function closeSheet(sheet) {
    if (!sheet) return;
    if (ui.closeSheet) ui.closeSheet(sheet);
  }
  function openSheet(sheet, trigger) {
    if (!sheet) return;
    if (ui.openSheet) ui.openSheet(sheet, trigger);
  }
  function setBadge(node, variant, text, dot) {
    if (!node) return;
    node.className = 'av-badge av-badge--' + variant;
    node.textContent = '';
    if (dot) {
      var dotNode = el('span', 'av-badge__dot');
      dotNode.setAttribute('aria-hidden', 'true');
      node.appendChild(dotNode);
    }
    node.appendChild(document.createTextNode(text));
  }
  function showResult(panel, title, text, focus) {
    var notice = panel ? qs('[data-result-notice]', panel) : null;
    if (!notice) return null;
    setText(notice, '[data-result-title]', title || '');
    setText(notice, '[data-result-text]', text || '');
    notice.hidden = false;
    if (focus !== false) focusNode(notice);
    return notice;
  }
  function readMotionMs(token, fallback) {
    try {
      var computed = window.getComputedStyle(document.documentElement).getPropertyValue(token).trim();
      if (!computed) return fallback;
      if (computed.slice(-2) === 'ms') return parseFloat(computed) || fallback;
      if (computed.slice(-1) === 's') return (parseFloat(computed) * 1000) || fallback;
    } catch (error) {}
    return fallback;
  }
  var expandMs = readMotionMs('--duration-slow', 320);
  var collapseMs = readMotionMs('--duration-normal', 220);

  /* ---------- Monitoring zones: smooth open / close ---------- */
  qsa('details.av-zone').forEach(function (details) {
    var summary = qs('summary', details);
    if (!summary) return;
    summary.addEventListener('click', function (event) {
      var body = qs('.av-zone__body', details);
      if (!body) return;
      event.preventDefault();
      if (details.dataset.animating === '1') return;
      if (reduceMotion || !body.animate) {
        details.open = !details.open;
        return;
      }
      details.dataset.animating = '1';
      var clearBody = function () {
        body.style.overflow = '';
        body.style.height = '';
        body.style.opacity = '';
        delete details.dataset.animating;
      };
      if (details.open) {
        var startHeight = body.getBoundingClientRect().height;
        body.style.overflow = 'hidden';
        var closeAnim = body.animate([
          { height: startHeight + 'px', opacity: 1 },
          { height: '0px', opacity: 0 }
        ], { duration: collapseMs, easing: 'cubic-bezier(0.4, 0, 1, 1)' });
        var closeDone = false;
        var finishClose = function () {
          if (closeDone) return;
          closeDone = true;
          try { closeAnim.cancel(); } catch (error) {}
          details.open = false;
          clearBody();
        };
        closeAnim.onfinish = finishClose;
        window.setTimeout(finishClose, collapseMs + 60);
      } else {
        details.open = true;
        body.style.overflow = 'hidden';
        body.style.height = '0px';
        body.style.opacity = '0';
        var targetHeight = body.scrollHeight;
        var openAnim = body.animate([
          { height: '0px', opacity: 0 },
          { height: targetHeight + 'px', opacity: 1 }
        ], { duration: expandMs, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' });
        var openDone = false;
        var finishOpen = function () {
          if (openDone) return;
          openDone = true;
          try { openAnim.cancel(); } catch (error) {}
          clearBody();
        };
        openAnim.onfinish = finishOpen;
        window.setTimeout(finishOpen, expandMs + 60);
      }
    });
  });

  /* ---------- Admin shell: drawer and section navigation ---------- */
  var shell = qs('[data-admin-shell]');
  var sidebar = qs('#admin-sidebar');
  var menuButton = qs('[data-admin-menu]');
  var backdrop = qs('[data-sidebar-backdrop]');
  var mobileQuery = window.matchMedia ? window.matchMedia('(max-width: 1023px)') : null;

  function isMobileNav() { return mobileQuery ? mobileQuery.matches : window.innerWidth <= 1023; }

  function initDrawer() {
    if (!sidebar || !menuButton) return;
    var drawerOpenState = false;

    function lockDrawerScroll(locked) {
      document.body.classList.toggle('ad-drawer-open', locked);
    }

    function focusableInDrawer() {
      return qsa('a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])', sidebar).filter(function (item) {
        return item.offsetParent !== null || item === document.activeElement;
      });
    }

    function setDrawer(open, restoreFocus) {
      if (!isMobileNav()) {
        drawerOpenState = false;
        sidebar.classList.remove('is-open');
        if (backdrop) backdrop.classList.remove('is-open');
        if (backdrop) backdrop.setAttribute('aria-hidden', 'true');
        menuButton.setAttribute('aria-expanded', 'false');
        lockDrawerScroll(false);
        sidebar.inert = false;
        return;
      }
      drawerOpenState = !!open;
      sidebar.classList.toggle('is-open', drawerOpenState);
      if (backdrop) {
        backdrop.classList.toggle('is-open', drawerOpenState);
        backdrop.setAttribute('aria-hidden', String(!drawerOpenState));
      }
      menuButton.setAttribute('aria-expanded', String(drawerOpenState));
      lockDrawerScroll(drawerOpenState);
      sidebar.inert = !drawerOpenState;
      if (drawerOpenState) {
        var first = focusableInDrawer()[0];
        if (first) window.setTimeout(function () { focusNode(first); }, 80);
      } else if (restoreFocus) {
        focusNode(menuButton);
      }
    }

    function syncInert() {
      if (isMobileNav()) {
        if (!drawerOpenState) sidebar.inert = true;
      } else {
        sidebar.inert = false;
        sidebar.classList.remove('is-open');
        if (backdrop) backdrop.classList.remove('is-open');
        if (backdrop) backdrop.setAttribute('aria-hidden', 'true');
        menuButton.setAttribute('aria-expanded', 'false');
        lockDrawerScroll(false);
        drawerOpenState = false;
      }
    }

    menuButton.addEventListener('click', function () {
      setDrawer(!drawerOpenState, false);
    });
    if (backdrop) backdrop.addEventListener('click', function () { setDrawer(false, true); });
    qsa('a[href]', sidebar).forEach(function (link) {
      link.addEventListener('click', function () {
        if (isMobileNav() && drawerOpenState) setDrawer(false, false);
      });
    });
    document.addEventListener('keydown', function (event) {
      if (!isMobileNav() || !drawerOpenState) return;
      if (event.key === 'Escape') {
        setDrawer(false, true);
        return;
      }
      if (event.key !== 'Tab') return;
      var items = focusableInDrawer();
      if (!items.length) return;
      var first = items[0];
      var last = items[items.length - 1];
      var active = document.activeElement;
      if (event.shiftKey && (active === first || !sidebar.contains(active))) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && (active === last || !sidebar.contains(active))) {
        event.preventDefault();
        first.focus();
      }
    });
    if (mobileQuery) {
      if (mobileQuery.addEventListener) mobileQuery.addEventListener('change', syncInert);
      else if (mobileQuery.addListener) mobileQuery.addListener(syncInert);
    }
    syncInert();
  }
  initDrawer();

  if (shell) {
    var panels = qsa('[data-admin-panel]', shell);
    var panelMap = {};
    panels.forEach(function (panel) { panelMap[panel.id] = panel; });
    var navLinks = qsa('[data-admin-nav]', shell);
    var titleNode = qs('[data-admin-title]', shell);

    function focusPanelHeading(panel) {
      if (!panel) return;
      var heading = qs('h1', panel);
      if (!heading) return;
      heading.setAttribute('tabindex', '-1');
      focusNode(heading);
    }

    function activatePanel(id, animateIcons) {
      if (!panelMap[id]) id = 'monitoring';
      panels.forEach(function (panel) { panel.hidden = panel.id !== id; });
      navLinks.forEach(function (link) {
        var active = link.getAttribute('href') === '#' + id;
        if (active) link.setAttribute('aria-current', 'page');
        else link.removeAttribute('aria-current');
      });
      var panel = panelMap[id] || panels[0];
      var title = panel && panel.dataset.title ? panel.dataset.title : id;
      if (titleNode) titleNode.textContent = title;
      document.title = title + ' — Админка Avari Cluster';
      if (ui.syncActiveIcons) ui.syncActiveIcons(animateIcons !== false);
      return panel;
    }

    function handleHash(fromUser) {
      var id = (window.location.hash || '').replace(/^#/, '');
      if (!panelMap[id]) id = 'monitoring';
      var panel = activatePanel(id, fromUser);
      if (fromUser) {
        window.scrollTo(0, 0);
        focusPanelHeading(panel);
      }
      return panel;
    }

    window.addEventListener('hashchange', function () { handleHash(true); });
    handleHash(false);
  }

  /* ---------- API node selector ---------- */
  qsa('[data-api-select]').forEach(function (select) {
    select.addEventListener('change', function () {
      var chip = select.closest('.ad-api');
      var selected = select.options[select.selectedIndex] ? select.options[select.selectedIndex].textContent : '';
      if (chip) {
        chip.setAttribute('title', 'Выбранный API-узел: ' + selected + '. Связь стабильна.');
        var shortLabel = chip.querySelector('[data-api-short]');
        if (shortLabel) shortLabel.textContent = select.value === 'b' ? 'B' : 'A';
      }
      var panel = qs('.ad-panel:not([hidden])');
      if (panel) showResult(panel, 'API-узел выбран', 'Текущий API-узел: ' + selected + '. Подключение активно, данные синхронизируются.', false);
    });
  });

  /* ---------- Search ---------- */
  function applySearchFilter(sheet, query) {
    if (!sheet) return;
    var items = qsa('[data-search-item]', sheet);
    var empty = qs('[data-search-empty]', sheet);
    var count = qs('[data-search-count]', sheet);
    var q = (query || '').trim().toLowerCase();
    var tokens = q ? q.split(/\s+/).filter(Boolean) : [];
    var shown = 0;
    items.forEach(function (item) {
      var haystack = ((item.textContent || '') + ' ' + (item.dataset.searchKeywords || '')).toLowerCase();
      var matches = tokens.every(function (token) { return haystack.indexOf(token) !== -1; });
      item.hidden = !matches;
      if (matches) shown += 1;
    });
    if (empty) empty.hidden = shown !== 0;
    if (count) count.textContent = q ? ('Найдено: ' + shown) : 'Быстрые переходы';
  }

  var searchForm = qs('[data-search-form]');
  var searchInput = qs('[data-search-input]');
  var searchClear = qs('[data-search-clear]');
  if (searchInput) {
    var syncSearchClear = function () {
      if (searchClear) searchClear.hidden = !searchInput.value;
    };
    searchInput.addEventListener('input', syncSearchClear);
    syncSearchClear();
  }
  if (searchClear) {
    searchClear.addEventListener('click', function () {
      if (!searchInput) return;
      searchInput.value = '';
      searchClear.hidden = true;
      searchInput.focus();
    });
  }
  if (searchForm) {
    searchForm.addEventListener('submit', function (event) {
      event.preventDefault();
      var sheet = qs('#search-sheet');
      if (!sheet) return;
      var query = searchInput ? searchInput.value.trim() : '';
      var sheetInput = qs('[data-search-sheet-input]', sheet);
      if (sheetInput) sheetInput.value = query;
      openSheet(sheet, searchForm);
      applySearchFilter(sheet, query);
    });
  }
  var searchSheet = qs('#search-sheet');
  if (searchSheet) {
    var searchSheetInput = qs('[data-search-sheet-input]', searchSheet);
    if (searchSheetInput) {
      searchSheetInput.addEventListener('input', function () { applySearchFilter(searchSheet, searchSheetInput.value); });
      var closeSearchResults = function () {
        applySearchFilter(searchSheet, searchSheetInput.value);
      };
      qsa('[data-search-item]', searchSheet).forEach(function (item) {
        item.addEventListener('click', function () { closeSheet(searchSheet); });
      });
      searchSheet._applyQuery = closeSearchResults;
    }
    qsa('[data-search-open]').forEach(function (trigger) {
      trigger.addEventListener('click', function () {
        var query = searchInput ? searchInput.value.trim() : '';
        if (searchSheetInput) searchSheetInput.value = query;
        window.setTimeout(function () { applySearchFilter(searchSheet, query); }, 0);
      });
    });
  }

  /* ---------- Loading buttons ---------- */
  function setButtonLoading(button, loading) {
    if (!button) return;
    button.disabled = loading;
    var spinner = qs('[data-btn-spinner]', button);
    if (spinner) spinner.hidden = !loading;
    var label = qs('[data-btn-label]', button);
    if (label) {
      if (!label.dataset.label) label.dataset.label = label.textContent;
      label.textContent = loading ? (label.dataset.loading || 'Загрузка…') : label.dataset.label;
    }
  }

  var refreshButton = qs('[data-refresh-monitoring]');
  if (refreshButton) {
    refreshButton.addEventListener('click', function () {
      if (refreshButton.disabled) return;
      var panel = refreshButton.closest('[data-admin-panel]');
      setButtonLoading(refreshButton, true);
      window.setTimeout(function () {
        setButtonLoading(refreshButton, false);
        var time = qs('[data-sync-time]', panel);
        if (time) time.textContent = 'только что';
        var select = qs('[data-api-select]');
        var apiName = select && select.options[select.selectedIndex] ? select.options[select.selectedIndex].textContent : 'API · Узел A';
        showResult(panel, 'Данные мониторинга обновлены', 'Проверки выполнены с ' + apiName + '. Состояние зон актуально на текущий момент.', true);
      }, reduceMotion ? 0 : 650);
    });
  }

  var checkAllButton = qs('[data-check-all]');
  if (checkAllButton) {
    checkAllButton.addEventListener('click', function () {
      if (checkAllButton.disabled) return;
      var panel = checkAllButton.closest('[data-admin-panel]');
      setButtonLoading(checkAllButton, true);
      window.setTimeout(function () {
        setButtonLoading(checkAllButton, false);
        showResult(panel, 'Проверка запущена', 'Проверяются 5 серверов и 3 каскада. Результаты появятся в зонах по мере завершения.', true);
      }, reduceMotion ? 0 : 750);
    });
  }

  /* ---------- Detailed check sheet ---------- */
  var CHECK_DATA = {
    'exit-b': {
      title: 'Детальная проверка · Exit B',
      meta: 'ID srv-exit-b-fi · источник: API · Узел A · 14:32:08',
      summary: 'Доступен с 1 из 4 проверенных узлов: Exit A. Не отвечает с API · Узел A, Entry A и Exit C.',
      verdict: 'Затронуто 14 профилей каскада Entry A → Exit B. Рекомендуется переключить Exit каскада на Exit A и повторить проверку.',
      rows: [
        { from: 'API · Узел A', check: 'TCP handshake', proto: 'VLESS · 443', transport: 'TCP', result: 'Ошибка: таймаут 5 с', ok: false },
        { from: 'Entry A · Нидерланды', check: 'UDP probe', proto: 'AmneziaWG · 51820', transport: 'UDP', result: 'Ошибка: нет ответа', ok: false },
        { from: 'Exit A · Нидерланды', check: 'TCP handshake', proto: 'VLESS · 443', transport: 'TCP', result: 'Успешно · 31 мс', ok: true },
        { from: 'Exit C · Германия', check: 'TLS handshake', proto: 'VLESS · 443', transport: 'TCP', result: 'Ошибка: таймаут 5 с', ok: false }
      ]
    },
    'exit-c': {
      title: 'Детальная проверка · Exit C',
      meta: 'ID srv-exit-c-de · источник: API · Узел A · 14:31:46',
      summary: 'Сервер отвечает по TCP, но 2 из 4 проверок не прошли: потеря пакетов 4,8% на UDP-проверках.',
      verdict: 'Признаки нестабильности или фильтрации UDP. Наблюдайте за каскадом Entry A → Exit C; при ухудшении переключите Exit на Exit A.',
      rows: [
        { from: 'API · Узел A', check: 'TCP handshake', proto: 'VLESS · 443', transport: 'TCP', result: 'Успешно · 38 мс', ok: true },
        { from: 'Entry A · Нидерланды', check: 'UDP probe', proto: 'AmneziaWG · 51820', transport: 'UDP', result: 'Ошибка: потеря пакетов 4,8%', ok: false },
        { from: 'Exit A · Нидерланды', check: 'UDP probe', proto: 'AmneziaWG · 51820', transport: 'UDP', result: 'Ошибка: нет ответа 2 из 5', ok: false },
        { from: 'API · Узел B (резерв)', check: 'TCP handshake', proto: 'VLESS · 443', transport: 'TCP', result: 'Успешно · 61 мс', ok: true }
      ]
    }
  };

  function fillCheckSheet(sheet, data) {
    if (!sheet || !data) return;
    setText(sheet, '[data-check-title]', data.title);
    setText(sheet, '[data-check-meta]', data.meta);
    setText(sheet, '[data-check-summary]', data.summary);
    setText(sheet, '[data-check-verdict]', data.verdict);
    var tbody = qs('[data-check-rows]', sheet);
    if (!tbody) return;
    tbody.textContent = '';
    data.rows.forEach(function (row) {
      var tr = document.createElement('tr');
      var tdFrom = el('td', null, row.from);
      tdFrom.setAttribute('data-label', 'Откуда');
      var tdCheck = el('td', null, row.check);
      tdCheck.setAttribute('data-label', 'Проверка');
      var tdProto = el('td', 'ad-mono', row.proto);
      tdProto.setAttribute('data-label', 'Протокол · порт');
      var tdTransport = el('td', null, row.transport);
      tdTransport.setAttribute('data-label', 'Транспорт');
      var tdResult = document.createElement('td');
      tdResult.setAttribute('data-label', 'Результат');
      setBadge(tdResult, row.ok ? 'success' : 'danger', row.result, true);
      tr.appendChild(tdFrom);
      tr.appendChild(tdCheck);
      tr.appendChild(tdProto);
      tr.appendChild(tdTransport);
      tr.appendChild(tdResult);
      tbody.appendChild(tr);
    });
  }

  qsa('[data-check-open]').forEach(function (button) {
    button.addEventListener('click', function () {
      var data = CHECK_DATA[button.dataset.checkKey || ''];
      if (!data) return;
      fillCheckSheet(qs('#check-sheet'), data);
    });
  });

  /* ---------- Switch Exit flow ---------- */
  var pendingSwitch = null;

  function openSwitchSheet(button) {
    var panel = button.closest('[data-admin-panel]');
    var issue = button.closest('[data-issue]');
    var cascade = button.closest('[data-cascade]');
    var key = button.dataset.switchKey || (issue && issue.dataset.issueKey) || (cascade && cascade.dataset.cascadeKey) || '';
    var target = button.dataset.switchTarget || (cascade && cascade.dataset.cascadeName) || (issue && issue.dataset.issueName) || 'Каскад';
    var profiles = button.dataset.switchProfiles || (cascade && cascade.dataset.cascadeProfiles) || (issue && issue.dataset.issueProfiles) || '—';
    var newExit = button.dataset.switchNewExit || 'Exit A';
    pendingSwitch = { panel: panel, key: key, target: target, profiles: profiles, newExit: newExit };
    var sheet = qs('#switch-exit-sheet');
    if (!sheet) return;
    setText(sheet, '[data-switch-target]', target);
    setText(sheet, '[data-switch-consequence]', 'Каскад «' + target + '» будет переведён на ' + newExit + '. Затронуто профилей: ' + profiles + '. Текущие подключения прервутся на несколько секунд.');
    setText(sheet, '[data-switch-profiles]', profiles);
    setText(sheet, '[data-switch-newexit]', newExit);
  }

  qsa('[data-switch-exit]').forEach(function (button) {
    button.addEventListener('click', function () { openSwitchSheet(button); });
  });

  var confirmSwitchButton = qs('[data-confirm-switch-exit]');
  if (confirmSwitchButton) {
    confirmSwitchButton.addEventListener('click', function () {
      if (!pendingSwitch) return;
      var ctx = pendingSwitch;
      pendingSwitch = null;
      var sheet = qs('#switch-exit-sheet');
      closeSheet(sheet);

      qsa('[data-issue-key="' + ctx.key + '"]').forEach(function (issue) {
        var badge = qs('[data-issue-badge]', issue);
        if (badge) setBadge(badge, 'warning', 'Ожидает повторной проверки', true);
        var confirmed = qs('[data-issue-confirmed]', issue);
        if (confirmed) {
          confirmed.hidden = false;
          setText(confirmed, '[data-issue-confirmed-text]', 'Exit переключён на ' + ctx.newExit + ' в 14:34. ' + ctx.profiles + ' профилей переведены. Требуется повторная проверка.');
        }
        var switchButton = qs('[data-switch-exit]', issue);
        if (switchButton) {
          switchButton.disabled = true;
          var switchLabel = qs('[data-switch-label]', switchButton);
          if (switchLabel) switchLabel.textContent = 'Exit переключён';
          else switchButton.textContent = 'Exit переключён';
        }
      });
      qsa('[data-cascade-key="' + ctx.key + '"]').forEach(function (cascade) {
        var badge = qs('[data-cascade-badge]', cascade);
        if (badge) setBadge(badge, 'warning', 'Ожидает проверки', true);
        var exitNode = qs('[data-cascade-exit]', cascade);
        if (exitNode) exitNode.textContent = ctx.newExit;
        var confirmed = qs('[data-cascade-confirmed]', cascade);
        if (confirmed) {
          confirmed.hidden = false;
          setText(confirmed, '[data-cascade-confirmed-text]', 'Exit переключён на ' + ctx.newExit + '. ' + ctx.profiles + ' профилей переведены, требуется повторная проверка.');
        }
        var switchButton = qs('[data-switch-exit]', cascade);
        if (switchButton) {
          switchButton.disabled = true;
          var switchLabel = qs('[data-switch-label]', switchButton);
          if (switchLabel) switchLabel.textContent = 'Ожидает проверки';
          else switchButton.textContent = 'Ожидает проверки';
        }
      });
      showResult(ctx.panel, 'Exit переключён', 'Каскад «' + ctx.target + '» переведён на ' + ctx.newExit + '. Затронуто профилей: ' + ctx.profiles + '. Попросите пользователя подтвердить подключение и повторите проверку.', true);
    });
  }

  /* ---------- Requests: approve / reject ---------- */
  var ROLE_LABELS = {
    standard: 'Стандарт',
    premium: 'Премиум',
    exclusive: 'Эксклюзив',
    test: 'Тест',
    admin: 'Админ'
  };
  var ROLE_HELP = {
    standard: 'Стандарт · 6 ключей, серверы из матрицы; сверх лимита — черновик и одобрение администратора.',
    premium: 'Премиум · 20 ключей, все общие серверы.',
    exclusive: 'Эксклюзив · без ограничений ключей на назначенных серверах; серверы отмечаются в матрице ролей. Эксклюзивные серверы бесплатны.',
    test: 'Тест · 1 профиль в каскаде на 7 дней; после истечения профили отключаются.',
    admin: 'Админ · все серверы, без ограничений ключей; не является плательщиком по умолчанию.'
  };
  var ROLE_LIMITS = {
    standard: '6 ключей · серверы из матрицы',
    premium: '20 ключей · все общие серверы',
    exclusive: 'Без ограничений на Private S · бесплатно',
    test: '1 профиль в каскаде · 7 дней',
    admin: 'Без ограничений · все серверы'
  };
  var ROLE_BADGE = {
    standard: 'info',
    premium: 'success',
    exclusive: 'warning',
    test: 'neutral',
    admin: 'neutral'
  };

  function pendingRequests() { return qsa('[data-request]'); }
  function updateRequestCount() {
    var count = pendingRequests().length;
    qsa('[data-requests-count]').forEach(function (node) {
      node.textContent = String(count);
      node.hidden = count === 0;
    });
    qsa('[data-requests-empty]').forEach(function (empty) { empty.hidden = count !== 0; });
    return count;
  }

  function addProcessedRequest(username, status, detail) {
    var list = qs('[data-request-processed]');
    if (!list) return;
    var row = el('div', 'ad-history-row');
    var main = el('div', 'ad-history-row__main');
    var dot = el('span', 'ad-history-row__dot ' + (status === 'Одобрена' ? 'ad-history-row__dot--success' : 'ad-history-row__dot--neutral'));
    dot.setAttribute('aria-hidden', 'true');
    var textWrap = document.createElement('div');
    textWrap.appendChild(el('strong', null, '@' + username));
    textWrap.appendChild(document.createTextNode(' · ' + status + ' · ' + detail));
    main.appendChild(dot);
    main.appendChild(textWrap);
    row.appendChild(main);
    row.appendChild(el('span', 'ad-history-row__meta', 'только что'));
    list.insertBefore(row, list.firstChild);
  }

  function updateApproveRoleHelp(sheet) {
    var select = qs('[data-approve-role]', sheet);
    if (!select) return;
    setText(sheet, '[data-approve-role-help]', ROLE_HELP[select.value] || '');
  }

  var pendingRequest = null;

  qsa('[data-request-approve]').forEach(function (button) {
    button.addEventListener('click', function () {
      var card = button.closest('[data-request]');
      if (!card) return;
      var sheet = qs('#approve-request-sheet');
      pendingRequest = {
        card: card,
        panel: card.closest('[data-admin-panel]'),
        username: card.dataset.requestUsername || 'user',
        inviter: card.dataset.requestInviter || ''
      };
      if (!sheet) return;
      setText(sheet, '[data-approve-username]', '@' + pendingRequest.username);
      setText(sheet, '[data-approve-inviter]', pendingRequest.inviter ? 'Пригласил: @' + pendingRequest.inviter : 'Приглашение не указано');
      var select = qs('[data-approve-role]', sheet);
      if (select) select.value = 'standard';
      updateApproveRoleHelp(sheet);
    });
  });

  var approveRoleSelect = qs('[data-approve-role]');
  if (approveRoleSelect) {
    approveRoleSelect.addEventListener('change', function () {
      updateApproveRoleHelp(approveRoleSelect.closest('.av-sheet'));
    });
  }

  var confirmApproveButton = qs('[data-confirm-approve]');
  if (confirmApproveButton) {
    confirmApproveButton.addEventListener('click', function () {
      if (!pendingRequest) return;
      var ctx = pendingRequest;
      pendingRequest = null;
      var sheet = qs('#approve-request-sheet');
      var select = qs('[data-approve-role]', sheet);
      var role = select ? select.value : 'standard';
      var roleLabel = ROLE_LABELS[role] || role;
      closeSheet(sheet);
      if (ctx.card && ctx.card.parentNode) ctx.card.parentNode.removeChild(ctx.card);
      addProcessedRequest(ctx.username, 'Одобрена', 'Роль «' + roleLabel + '» · уведомление в Telegram');
      updateRequestCount();
      showResult(ctx.panel, 'Заявка одобрена', '@' + ctx.username + ' получил роль «' + roleLabel + '». Пользователь уведомлён в Telegram; ключи создаёт самостоятельно.', true);
    });
  }

  qsa('[data-request-reject]').forEach(function (button) {
    button.addEventListener('click', function () {
      var card = button.closest('[data-request]');
      if (!card) return;
      var sheet = qs('#reject-request-sheet');
      pendingRequest = {
        card: card,
        panel: card.closest('[data-admin-panel]'),
        username: card.dataset.requestUsername || 'user',
        inviter: card.dataset.requestInviter || ''
      };
      if (!sheet) return;
      setText(sheet, '[data-reject-username]', '@' + pendingRequest.username);
      setText(sheet, '[data-reject-inviter]', pendingRequest.inviter ? 'Пригласил: @' + pendingRequest.inviter : 'Приглашение не указано');
      var reason = qs('[data-reject-reason]', sheet);
      if (reason) reason.value = '';
    });
  });

  var confirmRejectButton = qs('[data-confirm-reject]');
  if (confirmRejectButton) {
    confirmRejectButton.addEventListener('click', function () {
      if (!pendingRequest) return;
      var ctx = pendingRequest;
      pendingRequest = null;
      var sheet = qs('#reject-request-sheet');
      var reasonField = qs('[data-reject-reason]', sheet);
      var reason = reasonField ? reasonField.value.trim() : '';
      closeSheet(sheet);
      if (ctx.card && ctx.card.parentNode) ctx.card.parentNode.removeChild(ctx.card);
      addProcessedRequest(ctx.username, 'Отклонена', reason ? 'Причина: ' + reason : 'Причина не указана');
      updateRequestCount();
      showResult(ctx.panel, 'Заявка отклонена', '@' + ctx.username + ' — заявка отклонена. ' + (reason ? 'Причина: ' + reason + '. ' : 'Причина не указана. ') + 'Пользователь уведомлён в Telegram.', true);
    });
  }

  updateRequestCount();

  /* ---------- Role change for an existing user ---------- */
  var pendingUser = null;

  function updateRoleChangeHelp(sheet, currentRole) {
    var select = qs('[data-role-change-select]', sheet);
    var confirmBtn = qs('[data-confirm-role-change]', sheet);
    if (!select) return;
    var value = select.value;
    setText(sheet, '[data-role-change-help]', ROLE_HELP[value] || '');
    if (confirmBtn) confirmBtn.disabled = value === currentRole;
  }

  qsa('[data-role-change]').forEach(function (button) {
    button.addEventListener('click', function () {
      var row = button.closest('[data-user]');
      if (!row) return;
      var sheet = qs('#role-change-sheet');
      pendingUser = {
        row: row,
        panel: row.closest('[data-admin-panel]'),
        username: row.dataset.userUsername || 'user',
        name: row.dataset.userName || row.dataset.userUsername || 'Пользователь',
        currentRole: row.dataset.userRole || 'standard'
      };
      if (!sheet) return;
      setText(sheet, '[data-role-change-user]', pendingUser.name + ' · @' + pendingUser.username);
      setText(sheet, '[data-role-change-current]', ROLE_LABELS[pendingUser.currentRole] || pendingUser.currentRole);
      var select = qs('[data-role-change-select]', sheet);
      if (select) select.value = pendingUser.currentRole;
      updateRoleChangeHelp(sheet, pendingUser.currentRole);
    });
  });

  var roleChangeSelect = qs('[data-role-change-select]');
  if (roleChangeSelect) {
    roleChangeSelect.addEventListener('change', function () {
      if (pendingUser) updateRoleChangeHelp(roleChangeSelect.closest('.av-sheet'), pendingUser.currentRole);
    });
  }

  var confirmRoleChangeButton = qs('[data-confirm-role-change]');
  if (confirmRoleChangeButton) {
    confirmRoleChangeButton.addEventListener('click', function () {
      if (!pendingUser) return;
      var ctx = pendingUser;
      pendingUser = null;
      var sheet = qs('#role-change-sheet');
      var select = qs('[data-role-change-select]', sheet);
      var newRole = select ? select.value : ctx.currentRole;
      if (newRole === ctx.currentRole) return;
      var oldLabel = ROLE_LABELS[ctx.currentRole] || ctx.currentRole;
      var newLabel = ROLE_LABELS[newRole] || newRole;
      closeSheet(sheet);
      if (ctx.row) {
        ctx.row.dataset.userRole = newRole;
        var badge = qs('[data-user-role-badge]', ctx.row);
        if (badge) setBadge(badge, ROLE_BADGE[newRole] || 'info', newLabel, true);
        var limit = qs('[data-user-limit]', ctx.row);
        if (limit) limit.textContent = ROLE_LIMITS[newRole] || '';
      }
      showResult(ctx.panel, 'Роль изменена', ctx.name + ' (@' + ctx.username + '): роль «' + oldLabel + '» изменена на «' + newLabel + '». Доступ пересмотрен; несовместимые ключи отключены без восстановления, пользователь уведомлён в Telegram.', true);
    });
  }

  /* ---------- Role matrix ---------- */
  qsa('[data-matrix]').forEach(function (matrix) {
    var checks = qsa('.ad-matrix__check', matrix);
    var editButton = qs('[data-matrix-edit]', matrix);
    var saveButton = qs('[data-matrix-save]', matrix);
    var cancelButton = qs('[data-matrix-cancel]', matrix);
    var status = qs('[data-matrix-status]', matrix);
    var confirmSheetId = matrix.dataset.matrixConfirmSheet || '';
    var confirmSheet = confirmSheetId ? qs('#' + confirmSheetId) : null;
    var confirmButton = confirmSheet ? qs('[data-matrix-confirm]', confirmSheet) : null;
    var panel = matrix.closest('[data-admin-panel]') || matrix;
    var savedState = {};
    var pendingChanges = [];
    var pendingAffected = 0;
    var editing = false;

    function keyFor(check) { return check.dataset.role + '|' + check.dataset.server; }

    function readSavedState() {
      checks.forEach(function (check) {
        if (check.dataset.role === 'admin') savedState[keyFor(check)] = true;
        else savedState[keyFor(check)] = check.checked;
      });
    }

    function applyEditState(nextEditing, restoreSaved) {
      editing = !!nextEditing;
      matrix.classList.toggle('is-editing', editing);
      if (restoreSaved) {
        checks.forEach(function (check) {
          check.checked = check.dataset.role === 'admin' ? true : !!savedState[keyFor(check)];
        });
      }
      if (editing) {
        checks.forEach(function (check) {
          if (check.dataset.role === 'admin') {
            check.checked = true;
            check.disabled = true;
          }
        });
        var exclusiveChecked = {};
        checks.forEach(function (check) {
          if (check.dataset.role === 'exclusive') exclusiveChecked[check.dataset.server] = check.checked;
        });
        checks.forEach(function (check) {
          var role = check.dataset.role;
          var server = check.dataset.server;
          if (role === 'admin') {
            check.disabled = true;
          } else if (role === 'exclusive') {
            check.disabled = false;
          } else if (exclusiveChecked[server]) {
            check.checked = false;
            check.disabled = true;
          } else {
            check.disabled = false;
          }
        });
      } else {
        checks.forEach(function (check) { check.disabled = true; });
      }
      if (editButton) editButton.hidden = editing;
      if (saveButton) saveButton.hidden = !editing;
      if (cancelButton) cancelButton.hidden = !editing;
      if (editButton) editButton.setAttribute('aria-pressed', String(editing));
    }

    function collectChanges() {
      var changed = [];
      checks.forEach(function (check) {
        if (check.dataset.role === 'admin') return;
        var key = keyFor(check);
        if (!!savedState[key] !== check.checked) {
          changed.push({ check: check, to: check.checked });
        }
      });
      return changed;
    }

    function applySavedChanges(affected) {
      readSavedState();
      applyEditState(false, true);
      if (status) status.textContent = 'Изменения сохранены. Матрица обновлена; несовместимые ключи отключены, пользователи уведомлены в Telegram.';
      showResult(panel, 'Матрица ролей сохранена', 'Изменения вступили в силу. Затронуто пользователей: ' + affected + '. Несовместимые ключи отключены без восстановления, пользователи уведомлены в Telegram.', true);
    }

    readSavedState();
    applyEditState(false, true);

    if (editButton) {
      editButton.addEventListener('click', function () {
        applyEditState(true, true);
        if (status) status.textContent = 'Режим редактирования: отметьте серверы для ролей. Сервер, отмеченный у «Эксклюзива», становится недоступен остальным ролям, кроме администратора.';
        var first = checks.filter(function (check) { return !check.disabled; })[0];
        if (first) focusNode(first);
      });
    }

    checks.forEach(function (check) {
      check.addEventListener('change', function () {
        if (!editing) return;
        if (check.dataset.role === 'exclusive') {
          var server = check.dataset.server;
          checks.forEach(function (other) {
            if (other.dataset.server !== server || other === check) return;
            if (other.dataset.role === 'admin') {
              other.checked = true;
              other.disabled = true;
            } else if (other.dataset.role === 'exclusive') {
              return;
            } else if (check.checked) {
              other.checked = false;
              other.disabled = true;
            } else {
              other.disabled = false;
            }
          });
        }
        if (status) status.textContent = 'Есть несохранённые изменения. Нажмите «Сохранить» для подтверждения.';
      });
    });

    if (cancelButton) {
      cancelButton.addEventListener('click', function () {
        applyEditState(false, true);
        if (status) status.textContent = 'Изменения отменены. Матрица возвращена к исходному состоянию.';
        if (editButton) focusNode(editButton);
      });
    }

    if (saveButton) {
      saveButton.addEventListener('click', function () {
        var changes = collectChanges();
        if (!changes.length) {
          applyEditState(false, true);
          if (status) status.textContent = 'Изменений нет — матрица осталась прежней.';
          if (editButton) focusNode(editButton);
          return;
        }
        var rolesChanged = {};
        changes.forEach(function (change) { rolesChanged[change.check.dataset.role] = true; });
        var affected = 0;
        Object.keys(rolesChanged).forEach(function (role) {
          var count = parseInt(matrix.getAttribute('data-users-' + role) || '0', 10);
          if (!isNaN(count)) affected += count;
        });
        pendingChanges = changes;
        pendingAffected = affected;
        if (confirmSheet) {
          var list = qs('[data-matrix-changes]', confirmSheet);
          if (list) {
            list.textContent = '';
            changes.forEach(function (change) {
              var label = change.check.getAttribute('aria-label') || 'Доступ';
              list.appendChild(el('li', null, label + ': доступ ' + (change.to ? 'открыт' : 'закрыт')));
            });
          }
          setText(confirmSheet, '[data-matrix-affected]', 'Затронуто пользователей: ' + affected);
          openSheet(confirmSheet, saveButton);
        } else {
          applySavedChanges(affected);
        }
      });
    }

    if (confirmButton) {
      confirmButton.addEventListener('click', function () {
        if (!pendingChanges.length) return;
        var affected = pendingAffected;
        pendingChanges = [];
        pendingAffected = 0;
        if (confirmSheet) closeSheet(confirmSheet);
        applySavedChanges(affected);
      });
    }
  });

  /* ---------- Top-up requests ---------- */
  function pendingTopups() { return qsa('[data-topup][data-topup-pending="true"]'); }

  function updateTopupCount() {
    var count = pendingTopups().length;
    qsa('[data-topups-count]').forEach(function (node) {
      node.textContent = String(count);
      node.hidden = count === 0;
    });
    qsa('[data-topups-empty]').forEach(function (empty) { empty.hidden = count !== 0; });
    return count;
  }

  function prependBillingHistory(dotClass, text, meta) {
    var list = qs('[data-billing-history]');
    if (!list) return;
    var row = el('div', 'ad-history-row');
    var main = el('div', 'ad-history-row__main');
    var dot = el('span', 'ad-history-row__dot ' + dotClass);
    dot.setAttribute('aria-hidden', 'true');
    main.appendChild(dot);
    main.appendChild(el('span', null, text));
    row.appendChild(main);
    row.appendChild(el('span', 'ad-history-row__meta', meta));
    list.insertBefore(row, list.firstChild);
  }

  function markTopup(row, approved, reason) {
    if (!row) return;
    var username = row.dataset.topupUsername || 'user';
    var amount = row.dataset.topupAmount || '0';
    row.dataset.topupPending = 'false';
    var statusNode = qs('[data-topup-status]', row);
    if (statusNode) setBadge(statusNode, approved ? 'success' : 'neutral', approved ? 'Зачислено' : 'Отклонено', true);
    var actions = qs('[data-topup-actions]', row);
    if (actions && actions.parentNode) actions.parentNode.removeChild(actions);
    prependBillingHistory(approved ? 'ad-history-row__dot--success' : 'ad-history-row__dot--neutral', (approved ? 'Зачисление' : 'Отклонение платежа') + ' · @' + username + ' · ' + amount + ' ₮', 'только что');
    updateTopupCount();
  }

  var pendingTopup = null;

  qsa('[data-topup-approve]').forEach(function (button) {
    button.addEventListener('click', function () {
      var row = button.closest('[data-topup]');
      if (!row) return;
      var sheet = qs('#topup-approve-sheet');
      pendingTopup = {
        row: row,
        panel: row.closest('[data-admin-panel]'),
        username: row.dataset.topupUsername || 'user',
        amount: row.dataset.topupAmount || '0'
      };
      if (!sheet) return;
      setText(sheet, '[data-topup-username]', '@' + pendingTopup.username);
      setText(sheet, '[data-topup-amount]', pendingTopup.amount + ' ₮');
      setText(sheet, '[data-topup-confirm-label]', 'Зачислить ' + pendingTopup.amount + ' ₮');
    });
  });

  var confirmTopupApprove = qs('[data-confirm-topup-approve]');
  if (confirmTopupApprove) {
    confirmTopupApprove.addEventListener('click', function () {
      if (!pendingTopup) return;
      var ctx = pendingTopup;
      pendingTopup = null;
      var sheet = qs('#topup-approve-sheet');
      closeSheet(sheet);
      markTopup(ctx.row, true, '');
      showResult(ctx.panel, 'Платёж подтверждён', ctx.amount + ' ₮ зачислены на виртуальный баланс @' + ctx.username + '. Пользователь уведомлён в Telegram.', true);
    });
  }

  qsa('[data-topup-reject]').forEach(function (button) {
    button.addEventListener('click', function () {
      var row = button.closest('[data-topup]');
      if (!row) return;
      var sheet = qs('#topup-reject-sheet');
      pendingTopup = {
        row: row,
        panel: row.closest('[data-admin-panel]'),
        username: row.dataset.topupUsername || 'user',
        amount: row.dataset.topupAmount || '0'
      };
      if (!sheet) return;
      setText(sheet, '[data-topup-reject-username]', '@' + pendingTopup.username);
      setText(sheet, '[data-topup-reject-amount]', pendingTopup.amount + ' ₮');
      var reason = qs('[data-topup-reject-reason]', sheet);
      if (reason) reason.value = '';
    });
  });

  var confirmTopupReject = qs('[data-confirm-topup-reject]');
  if (confirmTopupReject) {
    confirmTopupReject.addEventListener('click', function () {
      if (!pendingTopup) return;
      var ctx = pendingTopup;
      pendingTopup = null;
      var sheet = qs('#topup-reject-sheet');
      var reasonField = qs('[data-topup-reject-reason]', sheet);
      var reason = reasonField ? reasonField.value.trim() : '';
      closeSheet(sheet);
      markTopup(ctx.row, false, reason);
      showResult(ctx.panel, 'Платёж отклонён', ctx.amount + ' ₮ от @' + ctx.username + ' не зачислены. ' + (reason ? 'Причина: ' + reason + '. ' : 'Причина не указана. ') + 'Пользователь уведомлён в Telegram.', true);
    });
  }

  updateTopupCount();

  /* ---------- Add node form ---------- */
  var addNodeForm = qs('[data-add-node-form]');
  if (addNodeForm) {
    addNodeForm.addEventListener('submit', function (event) {
      event.preventDefault();
      if (typeof addNodeForm.reportValidity === 'function' && !addNodeForm.reportValidity()) return;
      var nameField = qs('[name="node-name"]', addNodeForm);
      var hostField = qs('[name="node-host"]', addNodeForm);
      var roleField = qs('[name="node-role"]', addNodeForm);
      var regionField = qs('[name="node-region"]', addNodeForm);
      var costField = qs('[name="node-cost"]', addNodeForm);
      var name = nameField ? nameField.value.trim() : '';
      var host = hostField ? hostField.value.trim() : '';
      var role = roleField ? roleField.value : 'exit';
      var region = regionField ? regionField.value.trim() : '';
      var cost = costField ? costField.value.trim() : '';
      var roleNames = { api: 'API', entry: 'Entry', exit: 'Exit', exclusive: 'Эксклюзив' };
      var roleLabel = roleNames[role] || role;
      var costText = role === 'exclusive' ? 'Бесплатно · эксклюзив' : (cost ? cost + ' ₮/мес' : '—');
      var tbody = qs('[data-nodes-list]');
      if (tbody) {
        var tr = document.createElement('tr');
        var tdNode = el('td');
        tdNode.setAttribute('data-label', 'Узел');
        var userWrap = el('div', 'ad-table__user');
        userWrap.appendChild(el('strong', null, name));
        userWrap.appendChild(el('span', 'ad-mono', host));
        tdNode.appendChild(userWrap);
        var tdRole = el('td', null, roleLabel);
        tdRole.setAttribute('data-label', 'Роль');
        var tdRegion = el('td', null, region);
        tdRegion.setAttribute('data-label', 'Регион');
        var tdStatus = document.createElement('td');
        tdStatus.setAttribute('data-label', 'Статус');
        var badge = el('span', 'av-badge');
        setBadge(badge, 'info', 'Проверка', true);
        tdStatus.appendChild(badge);
        var tdLoad = el('td', null, '—');
        tdLoad.setAttribute('data-label', 'Нагрузка');
        var tdCost = el('td', null, costText);
        tdCost.setAttribute('data-label', 'Стоимость');
        var tdChecked = el('td', null, 'сейчас');
        tdChecked.setAttribute('data-label', 'Проверка');
        tr.appendChild(tdNode);
        tr.appendChild(tdRole);
        tr.appendChild(tdRegion);
        tr.appendChild(tdStatus);
        tr.appendChild(tdLoad);
        tr.appendChild(tdCost);
        tr.appendChild(tdChecked);
        tbody.appendChild(tr);
      }
      var sheet = addNodeForm.closest('.av-sheet');
      closeSheet(sheet);
      addNodeForm.reset();
      showResult(qs('#nodes'), 'Узел добавлен', '«' + name + '» (' + roleLabel + ' · ' + region + ') добавлен в список. Проверка доступности начнётся автоматически.', true);
    });
  }
})();

```

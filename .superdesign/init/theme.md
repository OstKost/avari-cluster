# Theme and tokens

## Part 1 — Compact token summary

- Default theme: dark. Themes applied with `data-theme="dark|light|fantasy"` on `<html>`.
- Visual direction: calm minimalism, dark by default, thin 1px borders, no hover lift, subtle state-colored glow, restrained admin motion.
- Base dark: canvas `#0A0C12`, subtle `#0E1118`, surfaces `#11151E` / `#151A24` / `#1B202B`, input `#121722`.
- Text dark: primary `#F2F5F8`, secondary `#C7D0DA`, muted `#8794A3`, disabled `#5E6A7A`, link `#7AD9FF`.
- Primary action: `#023661` (Navy 700), hover `#0A4A7A`, active `#062B4D`, text on primary `#F2F5F8` dark / `#FFFFFF` light.
- Fixed Tide accents: dark hover/loading `#0DC6FF`, attention `#FF9300` (on-fx `#0A0C12`); light hover/loading `#066B8A`, attention `#8A5600` (on-fx `#FFFFFF`); fantasy hover/loading `#5FD0C4`, attention `#D6A44A`.
- Status dark: success `#3FD99A`, warning `#FFB020`, danger `#FF6B6B`, info `#6FD9FF`, neutral `#C7D0DA`; each has `-soft` background.
- Monitoring zones dark: critical `#FF6B6B`, warning `#FFB020`, healthy `#3FD99A`, unknown `#9EABB8`; zone soft backgrounds derived from status colors. Order always red -> orange -> green.
- Light theme: canvas `#F7F9FB`, surfaces `#FFFFFF`, primary text `#0A0C12`, secondary `#3F4A5A`, muted `#667485`, action same `#023661`, link `#066B8A`, focus `#0A8FB8`, statuses `#116B43` / `#8A5600` / `#B42F35` / `#066B8A` / `#5E6A7A`.
- Fantasy theme: canvas `#0D0916`, surfaces `#181123` / `#1F172D` / `#261D33`, text `#F6F0E4` / `#D0C4DC` / `#A394B5`, action `#023661`, accents `#5FD0C4` / `#D6A44A`.
- Fonts: Manrope (display, headings), Inter (UI/body), JetBrains Mono (IDs, technical values, counters). Cyrillic supported.
- Type scale: xs 12, sm 14, base 16, md 18, lg 22, xl 28, 2xl 34, 3xl 44, 4xl 56, 5xl 72. Line heights 1.05 / 1.2 / 1.5 / 1.65 / 1.8.
- Spacing scale: 0, 4, 8, 12, 16, 20, 24, 32, 40, 48, 64, 80, 96, 128.
- Radii: xs 6, sm 10, md 14, lg 20, xl 28, 2xl 36, full 9999.
- Shell: sidebar 240px, collapsed 72px, topbar 64px; LK sidebar 248px, feed 640px, rail 320px, bottom tabs 60px.
- Motion: instant 50ms, fast 120ms, normal 200ms, slow 320ms, slower 480ms, ambient 12s (LK only); standard `cubic-bezier(0.22,1,0.36,1)`, out `cubic-bezier(0,0,0.2,1)`, spring only LK/game accents. Reduced motion disables animation/transitions.
- Breakpoints: xs 375, md 768, lg 1024, xl 1280, 2xl 1440.
- Default locale: Russian, with currency «Траффик» (`₮`).

## Part 2 — Raw source dumps

### `design-system/tokens/tokens.css`

```css
/* Avari Cluster — design tokens entry point.
   Import this file once at the app root. Dark is the default; set data-theme="light" or "fantasy" on <html>. */

@import url("../themes/dark.css");
@import url("../themes/light.css");
@import url("../themes/fantasy.css");

:root {
  /* Primitive color ramps */
  --av-color-ink-950: #07090F;
  --av-color-ink-900: #0A0C12;
  --av-color-ink-850: #0E1118;
  --av-color-ink-800: #11151E;
  --av-color-ink-750: #151A24;
  --av-color-ink-700: #1B202B;
  --av-color-ink-600: #252C38;
  --av-color-ink-500: #3A4352;
  --av-color-ink-400: #5E6A7A;
  --av-color-ink-300: #76828E;
  --av-color-ink-200: #9EABB8;
  --av-color-ink-100: #C7D0DA;
  --av-color-ink-50: #E8EDF2;
  --av-color-ink-0: #F7F9FB;

  --av-color-ember-700: #B9431F;
  --av-color-ember-600: #DB5227;
  --av-color-ember-500: #FC5315;
  --av-color-ember-400: #FF7A3D;

  --av-color-amber-700: #8A5600;
  --av-color-amber-600: #C56C00;
  --av-color-amber-500: #FF9300;
  --av-color-amber-400: #FFB020;

  --av-color-cyan-700: #066B8A;
  --av-color-cyan-600: #0A8FB8;
  --av-color-cyan-500: #0DC6FF;
  --av-color-cyan-400: #33CFFF;
  --av-color-cyan-300: #6FD9FF;

  --av-color-navy-900: #061B33;
  --av-color-navy-800: #04294A;
  --av-color-navy-700: #023661;
  --av-color-navy-600: #0B4B7E;

  --av-color-green-700: #116B43;
  --av-color-green-600: #178C57;
  --av-color-green-500: #22B573;
  --av-color-green-400: #3FD99A;

  --av-color-red-700: #8F2229;
  --av-color-red-600: #B42F35;
  --av-color-red-500: #F24C4C;
  --av-color-red-400: #FF6B6B;

  --av-color-violet-900: #0D0916;
  --av-color-violet-800: #181123;
  --av-color-violet-700: #261D33;
  --av-color-violet-600: #342845;
  --av-color-violet-500: #4B3A61;
  --av-color-violet-400: #8B6CFF;

  --av-color-gold-600: #B98B38;
  --av-color-gold-500: #D6A44A;
  --av-color-gold-400: #E6B866;
  --av-color-teal-500: #5FD0C4;
  --av-color-teal-400: #8FE4DA;

  /* Typography */
  --font-display: "Manrope", "Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
  --font-body: "Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
  --font-mono: "JetBrains Mono", ui-monospace, SFMono-Regular, "SF Mono", Menlo, monospace;

  --text-xs: 12px;
  --text-sm: 14px;
  --text-base: 16px;
  --text-md: 18px;
  --text-lg: 22px;
  --text-xl: 28px;
  --text-2xl: 34px;
  --text-3xl: 44px;
  --text-4xl: 56px;
  --text-5xl: 72px;

  --leading-tight: 1.05;
  --leading-snug: 1.2;
  --leading-normal: 1.5;
  --leading-relaxed: 1.65;
  --leading-loose: 1.8;

  --weight-regular: 400;
  --weight-medium: 500;
  --weight-semibold: 600;
  --weight-bold: 700;

  --tracking-tight: -0.03em;
  --tracking-heading: -0.02em;
  --tracking-normal: 0;
  --tracking-wide: 0.06em;

  /* Spacing */
  --space-0: 0px;
  --space-1: 4px;
  --space-2: 8px;
  --space-3: 12px;
  --space-4: 16px;
  --space-5: 20px;
  --space-6: 24px;
  --space-7: 32px;
  --space-8: 40px;
  --space-9: 48px;
  --space-10: 64px;
  --space-11: 80px;
  --space-12: 96px;
  --space-13: 128px;

  /* Radius */
  --radius-none: 0px;
  --radius-xs: 6px;
  --radius-sm: 10px;
  --radius-md: 14px;
  --radius-lg: 20px;
  --radius-xl: 28px;
  --radius-2xl: 36px;
  --radius-full: 9999px;

  /* Breakpoint values for JS/CSS docs; media queries use literal values. */
  --bp-xs: 375px;
  --bp-md: 768px;
  --bp-lg: 1024px;
  --bp-xl: 1280px;
  --bp-2xl: 1440px;
  --bp-3xl: 1536px;

  /* Motion */
  --duration-instant: 50ms;
  --duration-fast: 120ms;
  --duration-normal: 200ms;
  --duration-slow: 320ms;
  --duration-slower: 480ms;
  --duration-ambient: 12000ms;
  --duration-spin: 4s;

  --ease-standard: cubic-bezier(0.22, 1, 0.36, 1);
  --ease-in: cubic-bezier(0.4, 0, 1, 1);
  --ease-out: cubic-bezier(0, 0, 0.2, 1);
  --ease-spring: cubic-bezier(0.34, 1.56, 0.64, 1);

  /* z-index */
  --z-base: 0;
  --z-sticky: 10;
  --z-dropdown: 20;
  --z-overlay: 30;
  --z-modal: 40;
  --z-toast: 50;

  /* Component dimensions */
  --control-height-sm: 32px;
  --control-height-md: 44px;
  --control-height-lg: 48px;
  --control-padding-x-sm: 12px;
  --control-padding-x-md: 16px;
  --control-padding-x-lg: 20px;
  --touch-target-min: 44px;

  --badge-height: 28px;
  --badge-padding-x: 12px;
  --table-header-height: 44px;
  --table-row-height: 52px;

  --shell-sidebar-width: 240px;
  --shell-sidebar-collapsed-width: 72px;
  --shell-topbar-height: 64px;
  --lk-sidebar-width: 248px;
  --lk-feed-width: 640px;
  --lk-rail-width: 320px;
  --bottom-tab-height: 60px;
  --safe-area-bottom: env(safe-area-inset-bottom, 0px);

  --modal-width-sm: 480px;
  --modal-width-md: 560px;
  --modal-width-lg: 720px;
  --modal-padding: 24px;
  --sheet-radius-top: 28px;
  --sheet-padding: 20px;
  --sheet-max-height: 88dvh;
}

@media (prefers-reduced-motion: reduce) {
  :root {
    --duration-instant: 1ms;
    --duration-fast: 1ms;
    --duration-normal: 1ms;
    --duration-slow: 1ms;
    --duration-slower: 1ms;
    --duration-ambient: 1ms;
    --duration-spin: 1ms;
  }
}

```

### `design-system/themes/dark.css`

```css
:root,
[data-theme="dark"] {
  color-scheme: dark;

  --color-bg-canvas: #0A0C12;
  --color-bg-subtle: #0E1118;
  --color-bg-inverse: #F7F9FB;

  --color-surface-default: #11151E;
  --color-surface-raised: #151A24;
  --color-surface-overlay: #1B202B;
  --color-surface-input: #121722;
  --color-surface-hover: #161C27;
  --color-surface-selected: #1D2431;

  --color-text-primary: #F2F5F8;
  --color-text-secondary: #C7D0DA;
  --color-text-muted: #8794A3;
  --color-text-disabled: #5E6A7A;
  --color-text-inverse: #0A0C12;
  --color-text-link: #7AD9FF;

  --color-border-subtle: #1A202B;
  --color-border-default: #252C38;
  --color-border-strong: #3A4352;
  --color-border-focus: #0DC6FF;

  --color-action-primary: #023661;
  --color-action-primary-hover: #0A4A7A;
  --color-action-primary-active: #062B4D;
  --color-action-on-primary: #F2F5F8;
  --color-action-primary-soft: rgba(2, 54, 97, 0.35);
  --color-action-secondary: #0DC6FF;
  --color-action-on-secondary: #04151C;
  --color-action-secondary-soft: rgba(13, 198, 255, 0.12);

  --color-fx-hover: #0DC6FF;
  --color-fx-loading: #0DC6FF;
  --color-fx-attention: #FF9300;
  --color-on-fx: #0A0C12;
  --color-priority-navy: #0A4A7A;
  --color-priority-cyan: #0DC6FF;
  --color-priority-amber: #FF9300;
  --color-chart-profile: #2F6D9C;

  --color-focus-ring: #0DC6FF;

  --color-status-success: #3FD99A;
  --color-status-success-soft: rgba(34, 181, 115, 0.15);
  --color-status-warning: #FFB020;
  --color-status-warning-soft: rgba(255, 147, 0, 0.15);
  --color-status-danger: #FF6B6B;
  --color-status-danger-soft: rgba(242, 76, 76, 0.16);
  --color-status-info: #6FD9FF;
  --color-status-info-soft: rgba(13, 198, 255, 0.14);
  --color-status-neutral: #C7D0DA;
  --color-status-neutral-soft: rgba(118, 130, 142, 0.18);

  --color-monitoring-critical: #FF6B6B;
  --color-monitoring-critical-soft: rgba(242, 76, 76, 0.18);
  --color-monitoring-warning: #FFB020;
  --color-monitoring-warning-soft: rgba(255, 147, 0, 0.18);
  --color-monitoring-healthy: #3FD99A;
  --color-monitoring-healthy-soft: rgba(34, 181, 115, 0.18);
  --color-monitoring-unknown: #9EABB8;
  --color-monitoring-unknown-soft: rgba(118, 130, 142, 0.18);

  --color-currency: #F2F5F8;
  --color-overlay-backdrop: rgba(0, 0, 0, 0.68);
  --color-glass-bg: rgba(14, 17, 24, 0.78);
  --color-glass-border: rgba(255, 255, 255, 0.10);
  --color-ambient-a: rgba(2, 54, 97, 0.62);
  --color-ambient-b: rgba(13, 198, 255, 0.14);
  --color-ambient-c: rgba(6, 27, 51, 0.70);

  --shadow-sm: 0 1px 2px rgba(0, 0, 0, 0.35);
  --shadow-md: 0 12px 32px -16px rgba(0, 0, 0, 0.55);
  --shadow-lg: 0 28px 80px -32px rgba(0, 0, 0, 0.70);
  --shadow-focus: 0 0 0 2px #0A0C12, 0 0 0 4px #0DC6FF;
}

```

### `design-system/themes/light.css`

```css
[data-theme="light"] {
  color-scheme: light;

  --color-bg-canvas: #F7F9FB;
  --color-bg-subtle: #EEF1F5;
  --color-bg-inverse: #0A0C12;

  --color-surface-default: #FFFFFF;
  --color-surface-raised: #FFFFFF;
  --color-surface-overlay: #FFFFFF;
  --color-surface-input: #FFFFFF;
  --color-surface-hover: #F2F4F7;
  --color-surface-selected: #FBE9E2;

  --color-text-primary: #0A0C12;
  --color-text-secondary: #3F4A5A;
  --color-text-muted: #667485;
  --color-text-disabled: #94A0AF;
  --color-text-inverse: #FFFFFF;
  --color-text-link: #066B8A;

  --color-border-subtle: #EBEEF3;
  --color-border-default: #DDE2E9;
  --color-border-strong: #B9C3CF;
  --color-border-focus: #0A8FB8;

  --color-action-primary: #023661;
  --color-action-primary-hover: #0A4A7A;
  --color-action-primary-active: #062B4D;
  --color-action-on-primary: #FFFFFF;
  --color-action-primary-soft: #DCE8F2;
  --color-action-secondary: #066B8A;
  --color-action-on-secondary: #FFFFFF;
  --color-action-secondary-soft: #DDF3F8;

  --color-fx-hover: #066B8A;
  --color-fx-loading: #066B8A;
  --color-fx-attention: #8A5600;
  --color-on-fx: #FFFFFF;
  --color-priority-navy: #0A4A7A;
  --color-priority-cyan: #0A8FB8;
  --color-priority-amber: #C56C00;
  --color-chart-profile: #023661;

  --color-focus-ring: #0A8FB8;

  --color-status-success: #116B43;
  --color-status-success-soft: #DDF3E8;
  --color-status-warning: #8A5600;
  --color-status-warning-soft: #FFF0D0;
  --color-status-danger: #B42F35;
  --color-status-danger-soft: #FFE3E3;
  --color-status-info: #066B8A;
  --color-status-info-soft: #DDF6FF;
  --color-status-neutral: #5E6A7A;
  --color-status-neutral-soft: #E8EDF2;

  --color-monitoring-critical: #B42F35;
  --color-monitoring-critical-soft: #FFE3E3;
  --color-monitoring-warning: #8A5600;
  --color-monitoring-warning-soft: #FFF0D0;
  --color-monitoring-healthy: #116B43;
  --color-monitoring-healthy-soft: #DDF3E8;
  --color-monitoring-unknown: #5E6A7A;
  --color-monitoring-unknown-soft: #E8EDF2;

  --color-currency: #0A0C12;
  --color-overlay-backdrop: rgba(10, 12, 18, 0.32);
  --color-glass-bg: rgba(255, 255, 255, 0.78);
  --color-glass-border: rgba(10, 12, 18, 0.08);
  --color-ambient-a: rgba(2, 54, 97, 0.10);
  --color-ambient-b: rgba(13, 198, 255, 0.10);
  --color-ambient-c: rgba(2, 54, 97, 0.06);

  --shadow-sm: 0 1px 2px rgba(10, 12, 18, 0.06);
  --shadow-md: 0 12px 32px -18px rgba(10, 12, 18, 0.18);
  --shadow-lg: 0 28px 80px -34px rgba(10, 12, 18, 0.24);
  --shadow-focus: 0 0 0 2px #FFFFFF, 0 0 0 4px #0A8FB8;
}

```

### `design-system/themes/fantasy.css`

```css
[data-theme="fantasy"] {
  color-scheme: dark;

  --color-bg-canvas: #0D0916;
  --color-bg-subtle: #130D1E;
  --color-bg-inverse: #F6F0E4;

  --color-surface-default: #181123;
  --color-surface-raised: #1F172D;
  --color-surface-overlay: #261D33;
  --color-surface-input: #1B1427;
  --color-surface-hover: #22192F;
  --color-surface-selected: #2B203A;

  --color-text-primary: #F6F0E4;
  --color-text-secondary: #D0C4DC;
  --color-text-muted: #A394B5;
  --color-text-disabled: #6E607E;
  --color-text-inverse: #0D0916;
  --color-text-link: #8FE4DA;

  --color-border-subtle: #261D33;
  --color-border-default: #342845;
  --color-border-strong: #4B3A61;
  --color-border-focus: #5FD0C4;

  --color-action-primary: #023661;
  --color-action-primary-hover: #0A4A7A;
  --color-action-primary-active: #062B4D;
  --color-action-on-primary: #F6F0E4;
  --color-action-primary-soft: rgba(2, 54, 97, 0.42);
  --color-action-secondary: #5FD0C4;
  --color-action-on-secondary: #061A17;
  --color-action-secondary-soft: rgba(95, 208, 196, 0.14);

  --color-fx-hover: #5FD0C4;
  --color-fx-loading: #5FD0C4;
  --color-fx-attention: #D6A44A;
  --color-on-fx: #0A0C12;
  --color-priority-navy: #0A4A7A;
  --color-priority-cyan: #5FD0C4;
  --color-priority-amber: #D6A44A;
  --color-chart-profile: #5B6BA8;

  --color-focus-ring: #5FD0C4;

  --color-status-success: #6FDCA8;
  --color-status-success-soft: rgba(95, 208, 196, 0.16);
  --color-status-warning: #F0B35A;
  --color-status-warning-soft: rgba(214, 164, 74, 0.16);
  --color-status-danger: #FF7A86;
  --color-status-danger-soft: rgba(255, 122, 134, 0.16);
  --color-status-info: #7DDCF0;
  --color-status-info-soft: rgba(125, 220, 240, 0.14);
  --color-status-neutral: #C9BEDB;
  --color-status-neutral-soft: rgba(163, 148, 181, 0.18);

  --color-monitoring-critical: #FF7A86;
  --color-monitoring-critical-soft: rgba(255, 122, 134, 0.18);
  --color-monitoring-warning: #F0B35A;
  --color-monitoring-warning-soft: rgba(214, 164, 74, 0.18);
  --color-monitoring-healthy: #6FDCA8;
  --color-monitoring-healthy-soft: rgba(95, 208, 196, 0.18);
  --color-monitoring-unknown: #C9BEDB;
  --color-monitoring-unknown-soft: rgba(163, 148, 181, 0.18);

  --color-currency: #F6F0E4;
  --color-overlay-backdrop: rgba(4, 2, 9, 0.72);
  --color-glass-bg: rgba(19, 13, 30, 0.78);
  --color-glass-border: rgba(246, 240, 228, 0.10);
  --color-ambient-a: rgba(95, 208, 196, 0.16);
  --color-ambient-b: rgba(214, 164, 74, 0.12);
  --color-ambient-c: rgba(2, 54, 97, 0.28);

  --shadow-sm: 0 1px 2px rgba(2, 1, 6, 0.40);
  --shadow-md: 0 12px 32px -16px rgba(2, 1, 6, 0.60);
  --shadow-lg: 0 28px 80px -32px rgba(2, 1, 6, 0.78);
  --shadow-focus: 0 0 0 2px #0D0916, 0 0 0 4px #5FD0C4;
}

```

# Page dependency trees

## `design-system/style-tile.html`

- Entry: `design-system/style-tile.html`
- Inline page CSS importing `tokens/tokens.css` and Google Fonts
- Inline script (theme switch, zone animations, matrix edit mode, demo controls)

## `design-system/ui-kit.html`

- Entry: `design-system/ui-kit.html`
- `design-system/components/ui-kit.css`
  - `design-system/tokens/tokens.css`
    - `design-system/themes/dark.css`
    - `design-system/themes/light.css`
    - `design-system/themes/fantasy.css`
  - Google Fonts (Inter, JetBrains Mono, Manrope)
- `design-system/components/ui-kit.js`
- Inline docs layout CSS + inline SVG symbol sprite + demo sheet `#demo-sheet`

## `design-system/personal-cabinet.html`

- Entry: `design-system/personal-cabinet.html`
- `design-system/components/ui-kit.css` (+ tokens/themes above)
- `design-system/components/ui-kit.js`
- Inline SVG symbol sprite
- Sheets: config, pending, pay, create, details, settings
- Shell: `.lk-shell`, sidebar, topbar, feed, rail, bottom nav

## `design-system/admin.html`

- Entry: `design-system/admin.html`
- `design-system/components/admin.css`
  - `design-system/components/ui-kit.css` (+ tokens/themes/fonts above)
- `design-system/components/ui-kit.js` (themes, sheets, focus trap, animated nav icons, copy)
- `design-system/components/admin.js` (drawer, section hash routing, zones, search, detailed check sheet, switch Exit, request approve/reject, role change, matrix edit/confirm, top-up approve/reject, add node, API selector)
- Inline SVG symbol sprite
- Panels: monitoring, requests, users, roles, keys, nodes, cascades, billing, settings
- Sheets: check, switch-exit, approve-request, reject-request, role-change, matrix-confirm, topup-approve, topup-reject, add-node, search, notifications, profile

## `design-system/admin-ui-kit.html`

- Entry: `design-system/admin-ui-kit.html`
- `design-system/components/admin.css` + `ui-kit.css` + tokens/themes/fonts
- `design-system/components/ui-kit.js`
- `design-system/components/admin.js`
- Inline gallery layout CSS + inline SVG symbol sprite
- Sheets: `#uk-matrix-confirm-sheet`, `#uk-confirm-sheet`

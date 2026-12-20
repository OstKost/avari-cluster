# UI routes and prototypes

This is a static design-system prototype; pages are standalone HTML files opened via a local HTTP server (relative assets).

| Route / file | Title | Layout | Purpose |
|---|---|---|---|
| `design-system/style-tile.html` | Style Tile | Custom visual board | Colors, type, themes, role matrix demo, monitoring zone demo, billing preview |
| `design-system/ui-kit.html` | UI Kit · Личный кабинет | Docs topbar + content sections | Personal-cabinet component gallery |
| `design-system/personal-cabinet.html` | Личный кабинет | LK shell: sidebar + feed + rail, bottom nav on mobile | Composed adaptive personal cabinet, tabs, sheets, billing |
| `design-system/admin-ui-kit.html` | UI Kit · Админка | Docs topbar + content sections | Admin component gallery: shell, zones, check results, requests, users, interactive role matrix, billing, states, long strings |
| `design-system/admin.html` | Мониторинг — Админка | Admin shell + section panels, hash routes `#monitoring`, `#requests`, `#users`, `#roles`, `#keys`, `#nodes`, `#cascades`, `#billing`, `#settings` | Composed adaptive admin: monitoring default, detailed checks, Exit-confirm, approve/reject requests, role change, matrix edit/confirm, nodes add, billing top-ups |

## URL/state behavior (prototypes)

- Admin section switches via hash; topbar title and sidebar aria-current follow active panel.
- Admin filters/state reset on reload (prototype data is in-memory).
- Search sheet filters local quick-link results; empty state is distinct from initial list.
- Dialogs/sheets use overlay + Escape + focus trap + return focus.

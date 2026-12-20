# Extractable component catalog

The repo is static HTML/CSS/JS, not a React app. These reusable patterns can be extracted as Superdesign components or later ported to React.

## AdminSidebar
- Source: `design-system/admin.html` (`.ad-sidebar`), CSS `design-system/components/admin.css`, animated icons `design-system/components/ui-kit.js`
- Category: layout
- Description: Persistent admin navigation with brand, 9 section links, request counter, theme switch, collapsed/mobile states
- Extractable props: activeItem (string, default "monitoring"), requestCount (number, default 3)
- Hardcoded: brand mark, icon names, labels, CSS classes

## AdminTopbar
- Source: `design-system/admin.html` (`.ad-topbar`)
- Category: layout
- Description: Sticky 64px topbar with page title, API node select+status, search, requests counter, notifications counter, admin profile
- Extractable props: pageTitle (string), requestCount (number), unreadCount (number), apiNode (string)
- Hardcoded: labels, icon names, all CSS

## MonitoringZone
- Source: `design-system/admin.html` (`details.av-zone`), CSS `.av-zone*`
- Category: basic
- Description: Collapsible monitoring zone with colored left accent, badge count, summary meta, rotating chevron, animated open/close
- Extractable props: variant ("critical"|"warning"|"healthy"), count (number), title (string), meta (string), open (boolean)
- Hardcoded: chevron markup, CSS tokens

## IssueCard
- Source: `design-system/admin.html` (`.ad-issue`)
- Category: basic
- Description: Diagnostic problem summary: icon, title, consequence, status badge, source/time/affected meta, detailed check and switch Exit actions
- Extractable props: title, consequence, statusLabel, statusVariant, source, time, affected, actionLabels
- Hardcoded: layout classes, icons

## RequestCard
- Source: `design-system/admin.html` (`.ad-request`)
- Category: basic
- Description: Access request card with @username, optional inviter, status badge, approve/reject actions
- Extractable props: username, inviter, createdAt, statusLabel
- Hardcoded: initial avatar, actions, CSS

## DataTable / StackedTable
- Source: `design-system/admin.html` (`.ad-table.ad-table--stack`)
- Category: basic
- Description: Admin table converting to labelled records at <=767px
- Extractable props: columns, rows, caption
- Hardcoded: table classes and `data-label` convention

## RoleMatrix
- Source: `design-system/admin.html` and `design-system/admin-ui-kit.html` (`[data-matrix]`), logic `admin.js`
- Category: basic
- Description: Interactive role x server matrix; view shows ✓/—, edit enables checkboxes, exclusive assigns server and locks other roles; save opens confirmation
- Extractable props: roles, servers, initialAccess, usersCounts, editable (boolean)
- Hardcoded: matrix CSS, check UI, status texts

## BillingSummary / PaymentRow
- Source: `design-system/admin.html` (`.ad-stat`, `.ad-payment`, `.ad-billing-stack`)
- Category: basic
- Description: Shared-contour budget stats, 37.5/37.5/25 stack, pending top-up rows with confirm/reject
- Extractable props: budget, formula, components, payerCount, payment rows
- Hardcoded: labels, currency mark, CSS

## ConfirmDialog
- Source: `design-system/admin.html` (`.av-sheet.av-sheet--desktop` + `.ad-confirm-target`, `.ad-confirm-list`), CSS `ui-kit.css`/`admin.css`, focus logic `ui-kit.js`
- Category: basic
- Description: Modal (desktop) / bottom sheet (mobile) with named object, consequence, irreversible warning, safe initial focus via `data-autofocus`, Escape/focus trap/return focus
- Extractable props: title, description, target, consequence, confirmLabel, variant, open
- Hardcoded: close icon, handle, CSS

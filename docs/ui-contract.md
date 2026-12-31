# Adminity UI contract

Status: approved design contract.

This document defines the target UI. The existing scaffold may still differ in some sizes and icon usage; bring those implementations in line with this contract.

## Approved parity decisions

- Reproduce Tungsten's sections and behavior 1:1.
- Align all dimensions to the UI8Kit 8+4 grid. Standard controls are **40px** high; compact controls are **32px** high.
- Use radii from the UI8Kit scale: **0, 4, 8, 12, 16px**, plus fully rounded shapes for pills and circles.
- Use **Iconoir solid** icons. Where no good solid icon exists, use the corresponding **Iconoir regular** icon from the same family.
- Use cursor pagination.
- Use a mobile **Sheet** menu below **1024px**.

Reference: [tungsten-inventory.md](tungsten-inventory.md), [icons-map.md](icons-map.md), [skins](../packages/tokens/README.md).

## Principles

- Adminity is the admin UI over fastygo/server and fastygo/crm. Match Tungsten's product sections and visual language, subject to the owner's API-first, mobile-first, grid, skin and icon requirements.
- Build with Svelte 5 runes and UI8Kit primitives. Generate Svelte directly into the relevant package folders; do not publish to a registry.
- API-first: every screen consumes Entity v3 metadata and REST/JSON data. Derive forms, columns, filters and actions from that metadata. Enforce permissions on the server; hide or disable UI actions according to the same permissions. Never render password hashes; show PII only with explicit permission.
- Compose UI from UI8Kit primitives using their `tag`/`as` retagging. Use semantic tokens only. Supply visible text through props or a translation dictionary.
- Preserve Tungsten's IBM Plex Sans font (SIL OFL 1.1), grouped sidebar, card sections, filter chips, status badges and content order.
- The owner requires the 8+4 grid for this work. Apply it to shared layouts and to the Adminity screens specified here.

### Relationship to shared UI8Kit rules

The shared `ui8kit/contract` specifies Lucide icons. For Adminity, the approved owner decision is Iconoir solid with Iconoir regular fallbacks; use [the icon mapping](icons-map.md) and `packages/icons/mapping.json`.

The shared contract limits mandatory 8+4 checks to prototypes and layouts. Adminity applies the 8+4 grid to both shared components and admin screens. Entity v3 is Adminity's source of data; generate screens from that metadata.

## Existing component inventory

The shared visual specifications are in [`packages/specs/design/`](../packages/specs/design/). CMS components use [`ui8kit/editory`](https://github.com/ui8kit/editory) for rich text and the current Entity v3 schema ([`fastygo/entity`](https://github.com/fastygo/entity), `urn:smarty-cab:entity:3`) for data, relations and taxonomies. Adminity generates its own primitives into `packages/ui/ui/`; the running panel composes them in `web/src/`. Do not edit generated primitives by hand.

| Components | Source |
| --- | --- |
| RichText | `ui8kit/editory`, `packages/specs/design/components/rich-text-editor.json`; Entity v3 `text` fields with format `markdown` |
| MediaView, TaxonomyView, Preview | Entity v3 media, hierarchy and publishing fields; `packages/specs/design/components/media-library.json`, `taxonomy-tree.json`, `preview.json` |
| AdminShell, Sidebar, TopBar, SearchPalette | `web/src/components/`, `packages/specs/design/components/` |
| Nav, Button, Link, Form, Input, Textarea, Select, SelectOption, SelectOptGroup, Checkbox, Radio, Switch, Label | `packages/ui/ui/`, `packages/specs/design/components/` |
| Dialog, Card, CardHeader, CardTitle, CardDescription, CardContent, Badge, Avatar, Disclosure, Summary | `packages/specs/design/components/` |
| Block, Box, Grid, Group, Inline, Stack, Icon, Image, Picture, Source, Meter, Progress, Separator, Text, Title | `packages/ui/ui/` |

Props named below are proposed contracts. Check and adapt them to the generated UI8Kit primitive APIs during implementation; existing component internals were not treated as a fixed API.

## Screen mapping

`+` marks a component that must be added (specified below).

| Tungsten screen / component | Adminity UI8Kit Svelte composition | Notes |
| --- | --- | --- |
| App shell, `App.tsx` | AdminShell + Sidebar + TopBar + Nav + Sheet + Disclosure | Desktop sidebar from `lg`; Sheet below `lg`. Group resources and custom pages; show counts with Badge. |
| User menu and tenant switcher | Avatar + DropdownMenu+ + Select | Tenant change invalidates cached data and resets list cursors. |
| Login, password recovery | LoginView + Form + Input + Label + Button | Development-only test login now; Authfly later. |
| Home dashboard | DashboardView + Grid + Card + Chart+ + PayloadFields | Stats above charts; latest records below. |
| User dashboards | DashboardView + Dialog + Form + DataTable+ + DropdownMenu+ | Create, edit, share and delete dashboards. |
| Resource list | ResourceView + DataTable+ + Pagination+ + Tabs+ | Server-side search, sorting, filtering; URL stores list state. |
| Filters | Inline + Badge + DropdownMenu+ + Select + Combobox+ + DatePicker+ + Sheet | Desktop filter chips; mobile filters open in a Sheet. |
| Saved views | DropdownMenu+ + Dialog + Input | Save search, filters, sorting and visible columns. |
| Column picker | DropdownMenu+ with checkbox items | Keep at least one identifying column visible. |
| Create / edit form | Form + Label + PayloadFields + PayloadField + Card + Tabs+ | Sections, tabs and wizard steps. Map server validation errors to fields. |
| Inline editing | Input / Select / Switch in DataTable+ cells and detail view | Enter or blur saves; Escape cancels. Revert on server error. |
| Record detail | Card + Tabs+ + PayloadField + DataTable+ + Dialog | Overview, related records and history. Related create/edit uses Dialog on desktop and Sheet on mobile. |
| Bulk and row actions | DataTable+ + DropdownMenu+ + Dialog + Form + Toast+ | Confirm destructive actions; support action input forms. |
| Trash | ResourceView + DataTable+ + Tabs+ + Dialog | Separate trash view; Restore and permanent Delete according to permissions. |
| Export and import | DropdownMenu+ + Dialog + Input + DataTable+ + Progress | CSV and XLSX export with current query; CSV import with dry-run errors. |
| Ctrl+K search | SearchPalette + Dialog + Input | Ctrl+K / Cmd+K; results grouped by resource. |
| Media and lightbox | MediaView + Image + Dialog + Progress | Upload, reorder, alt text, preview; private files remain permission-checked. |
| Users and roles | ResourceView + DataTable+ + PayloadFields + Checkbox | Users are an Entity v3 resource; roles use a permission matrix. |
| Profile and security | Form + Card + Input + Dialog | Profile, password, two-factor setup. |
| Settings | Form + Card + PayloadFields + Tabs+ | Use the same field renderer as resources. |
| Custom pages | Block + Grid + Card + RichText + DataTable+ + Chart+ + Form | Render registered block types; safe fallback for unknown blocks. |
| Activity log | DataTable+ + Disclosure + Pagination+ + Avatar | Before/after changes; global and per-record history. |
| Notifications and toasts | DropdownMenu+ + Badge + Toast+ | Mark read individually and all at once. |
| Appearance | Card + Radio + Tabs+ | Independent skin, color mode and density choices with live preview. |
| Calendar plugin | Calendar+ + Tabs+ + Badge + Sheet | Month, week and agenda views; default to agenda on mobile. |
| Health plugin | DashboardView + Card + Badge + DataTable+ + Button | Show check status, duration and message; manual refresh. |
| Log viewer plugin | ResourceView + DataTable+ + Tabs+ + Sheet | Level and date filters; structured fields in detail Sheet. |
| Queue monitor plugin | DashboardView + Tabs+ + Chart+ + DataTable+ + DropdownMenu+ | Jobs, failed jobs, scheduled tasks; retry and delete. |
| Backups plugin | ResourceView + DataTable+ + Button + Badge + Dialog | Create and download backups; show manual restoration instructions. |
| Impersonation plugin | DropdownMenu+ + Dialog + persistent warning banner | Banner remains visible until the user returns to their account. Deferred until real user authentication exists. |
| MCP plugin | ResourceView + DataTable+ + Dialog + Input | Create and revoke keys; display a new secret only once. |
| Loading, empty, error, not found | Skeleton+ + EmptyState+ + Card + Button | Distinct messages for no records and no filtered results. |

## Entity v3 field mapping

Canonical types below are from [`fastygo/entity`](https://github.com/fastygo/entity), `v3/field-types.json`. PayloadFields dispatches each field to PayloadField, which applies this mapping.
Nullable values render as an em dash in lists and details. Read-only fields render as read-only values and are not submitted. Hidden fields are omitted entirely.

| Entity v3 type | Form | List cell | Detail / filter |
| --- | --- | --- | --- |
| `string` | Input + Label | Truncated text; first identifying column links to record | Full text. Filter: Input with contains search. |
| `text` | Textarea; RichText for rich-text content, Textarea with preview tabs for `markdown` | One- or two-line plain-text excerpt | Full sanitized content. Filter: text search when supported. |
| `number` (Entity v3: `integer`, `decimal`) | Input type number for integers; Input with `inputmode="decimal"` for decimals, preserving decimal strings | Right-aligned, locale-formatted tabular number | Localized value. Filter: minimum and maximum inputs. |
| `boolean` | Switch for immediate/independent settings; Checkbox for consent or grouped choices | Check icon or dash with accessible Yes/No text; Switch when inline editing is allowed | Yes/No. Filter: Select with Any / Yes / No. |
| `options` (Entity v3: `enum`) | Select; Radio for 2-4 short choices; Combobox+ for long lists; Checkbox group or multi-Combobox+ for multiple values | Badge with semantic tone | Badge. Filter: Select or Combobox+. |
| `money` | Input with `inputmode="decimal"` and currency addon | Right-aligned Intl.NumberFormat currency | Currency-formatted value. Filter: minimum and maximum. Transport integer minor units; never use floating-point arithmetic for money. |
| `date` | DatePicker+ | Localized date without timezone conversion | Localized date. Filter: DatePicker+ range. |
| `datetime`, `timestamp` | DatePicker+ with time Input | Localized date/time; optional relative time | Full date/time with timezone. Send ISO 8601 UTC. Filter: DatePicker+ range. |
| `belongsTo` | Combobox+ single, asynchronous search | Link to related record title | Link. Filter: Combobox+. |
| `manyToMany` | Combobox+ multiple with removable Badge chips | First few Badge chips and a remaining count | Linked Badge list. Filter: multi-Combobox+. |
| `media` (Entity v3 formats `media`, `file`) | MediaView picker + upload Input inside Dialog/Sheet; Progress during upload | Image thumbnail or file name and count | Image, gallery or download Link. Not sortable unless the API declares it. |
| `json` | Textarea in monospace with JSON validation; KeyValue or Repeater composition when the schema defines pairs or items | Compact summary; expandable with Disclosure | Formatted, escaped JSON in Disclosure. No generic filter unless declared. |

String formats: `email` -> Input type email; `url` -> Input type url; `slug` -> Input generated from a source field until manually edited; `color` -> Input type color plus a text Input.
Additional Tungsten fields: password -> write-only password Input; time -> Input type time; tags -> multi-Combobox+ allowing new values; hidden -> no visible control. Unknown field types render a read-only value and must not silently discard data.

Every form field has a Label, optional help text and an error message connected through `aria-describedby`. Set `aria-invalid` and `aria-required` as appropriate. Focus the first invalid field after submission.

## Breakpoints and responsive behavior

Base styles target mobile; add wider layouts with `min-width` media queries.

| Name | Minimum width | Layout |
| --- | --- | --- |
| Base | 0 | Single column; page padding 16px; navigation in Sheet; tables render as stacked record cards or a locally scrollable table. |
| `sm` | 640px | Two-column form sections where appropriate; still Sheet navigation. |
| `md` | 768px | Two-column dashboard cards; resource tables may show priority columns. Still Sheet navigation. |
| `lg` | 1024px | Persistent 240px sidebar; full data tables; page padding 24px. |
| `xl` | 1280px | Up to four stat cards; multi-column forms as declared by schema. |
| `2xl` | 1536px | Content may expand to a centered maximum width of 1536px. |

### Mobile sheet menu

- Below 1024px, TopBar contains a menu Button with `aria-expanded`, `aria-controls` and an accessible label.
- The Sheet opens from the inline start, contains the same navigation groups, tenant switcher, search and user actions as the desktop sidebar, and marks the current page with `aria-current="page"`.
- Sheet is modal: trap focus, lock background scrolling, close on Escape, backdrop click or navigation, and restore focus to the trigger. Close it when the viewport reaches `lg`.
- Width: minimum of 320px and the viewport width minus 48px; respect safe-area insets.
- Do not render duplicate interactive navigation landmarks; inactive variants are hidden from assistive technology.

### Other responsive behavior

- Dialogs become bottom Sheets or full-screen Sheets on small screens when their content needs the space.
- Form action bars may stick to the bottom on mobile, with safe-area padding.
- Never cause page-level horizontal scrolling. Wide tables scroll within their own region.
- Keyboard focus order follows visual order. Use logical CSS properties to support RTL.

## Grid, density and sizes

- Layout spacing and dimensions: multiples of **8px**.
- **4px** increments are allowed only inside small controls (buttons, inputs, badges, checkboxes, icon badges). Prefer 8px multiples for the outer size of controls as well.
- No 2px, 6px, 10px, 14px, 18px or 36px layout values. Exceptions: 1px borders, hairline separators and focus rings.
- Keep `--spacing: 0.25rem`. Do not scale the global spacing unit for compact density.

| Element | Comfortable (default) | Compact |
| --- | --- | --- |
| Page padding | 16px mobile; 24px from `lg`; 32px from `xl` | 16px mobile; 16px from `lg` |
| Gap between sections / cards | 24px | 16px |
| Card padding | 16px mobile; 24px from `md` | 16px |
| Gap between form fields | 16px | 16px; label-to-control gap 8px |
| Table header height | 40px | 32px |
| Table row minimum height | 48px | 40px |
| Table cell padding | 8px vertical, 16px horizontal | 8px vertical, 8px horizontal |
| Default button, input, select, combobox | 40px high | 32px high |
| Large button / touch control | 48px high | 48px high on touch devices |
| Small internal control | 32px high | 32px high |
| Control internal padding | 8px vertical, 12px or 16px horizontal | 4px vertical, 8px or 12px horizontal |
| Icon and label gap inside control | 8px | 4px or 8px |
| Icons | 16px in controls; 24px in prominent navigation or empty states | 16px |
| Badge | 24px high; 4px vertical and 8px horizontal internal padding | Same |
| Checkbox / radio | 16px visual control within a larger label/hit area | Same |
| Avatar | 32px default; 24px small; 40px large | Same |
| Sidebar | 240px wide | 240px wide |
| Top bar | 56px high | 48px high |
| Sheet | 320px wide for navigation | Same |

On coarse-pointer devices, interactive targets are at least 48px high in either density, including by extending the clickable label around small controls.

Typography preserves Tungsten's readable text: mainly 14px body text, with 12px supporting text and larger headings. Use line heights on the grid where practical: 12/16, 14/24, 16/24, 24/32. Use 16px input text on mobile to avoid browser zoom.

| Radius token | Sky and Minimal | Grafite | Use |
| --- | --- | --- | --- |
| `--radius-sm` | 4px | 4px | Small internal controls |
| `--radius`, `--radius-md` | 8px | 4px | Buttons, inputs, general controls |
| `--radius-lg` | 12px | 8px | Cards and dialogs |
| `--radius-xl` | 16px | 12px | Large sheets and panels |
| `--radius-full` | Full | Full | Avatars, switches, pill badges |

These values follow UI8Kit's radius scale in `codegen-x/ui8kit:packages/taste-data/src/taste.ts`. Borders are 1px. The focus ring is 2px with a 2px offset.

## Icons

Use `packages/icons/mapping.json` to resolve semantic icon names. Render Iconoir solid icons by default and Iconoir regular icons only for entries marked `regular`. See [icons-map.md](icons-map.md). Semantic icon files are stored in `packages/icons/solid/` and `packages/icons/regular/`, as specified by [ADR-0001](adr/ADR-0001-architecture-and-layout.md). The existing icon loader resolves these semantic names directly.

## Required new components

All components expose disabled, loading and error states where relevant, use tokens only, and follow Svelte 5 snippets and callback props.

### DataTable

- Props: `columns`, `rows`, `rowKey`, `sort`, `selection`, `loading`, `error`, `density`, selectable row actions and bulk actions; cell snippet per column.
- Server-driven sorting with `aria-sort`; only columns declared sortable are interactive.
- Select current page with an indeterminate header Checkbox; selection uses stable record IDs. Bulk selection across all filtered results requires a separate explicit action.
- Sticky header and optional pinned action column; footer totals cover the entire filtered result when supplied by the API.
- Mobile: stacked cards with primary title, a few secondary fields and the same actions; allow switching to a scrollable table.
- Render EmptyState and Skeleton states. Use semantic table markup inside the UI8Kit table primitive.

### Pagination (cursor)

- Props: `nextCursor`, `previousCursor` (optional), `limit`, `loading`, optional `total`.
- Buttons: First, Previous, Next. Keep a client-side cursor stack if the API only returns a next cursor. Do not display invented page numbers.
- Reset to the first cursor when search, filters, tab, sort, tenant or page size changes.
- Default limits: 24, 48, 96. The API supplies allowed limits if different.
- Disable navigation while loading; announce the resulting range through a polite live region.

### Tabs

- Props: `items` (id, label, count, disabled), `value`.
- WAI-ARIA `tablist`, `tab`, `tabpanel`; roving tabindex, Left/Right arrows, Home/End. Use navigation links instead when tabs only change routes.
- Scroll horizontally on mobile. Preserve form values when switching form tabs; mark tabs containing validation errors.

### DropdownMenu

- Props: `items`, trigger snippet, alignment. Supports actions, links, checkbox items, radio groups, separators and destructive items.
- Trigger has `aria-haspopup="menu"` and `aria-expanded`. Arrow keys move, Enter/Space activate, Escape closes and restores focus.
- Render in a top layer so table overflow does not clip it.

### Toast

- Props: `tone` (neutral, success, warning, danger), `title`, `description`, optional action, `duration`.
- Polite live region for success; assertive region for errors. Pause dismissal on hover or focus; provide a dismiss button.
- Mobile: top or bottom, full width minus 16px insets. Desktop: bottom inline-end, 384px wide. At most three visible.

### Combobox

- Props: `mode` (single/multiple), `value`, `loadOptions`, `getLabel`, `disabled`, `clearable`.
- Single mode stores one ID for `belongsTo`; multiple mode stores an ID array for `manyToMany`.
- Debounced server search (250ms), cursor-based loading of more options, initial labels fetched for existing IDs.
- Preserve links to records the user cannot see when saving, as Tungsten does.
- `role="combobox"`, listbox options, `aria-activedescendant`; keyboard selection; Backspace removes the last chip when appropriate. Mobile option list may appear in a Sheet.

### DatePicker / Calendar

- DatePicker props: `mode` (date/datetime/range), `value`, `min`, `max`, `timezone`, `locale`.
- Calendar props: `view` (month/week/agenda), `date`, `events`, permission-aware create action.
- Desktop popover; mobile Sheet. Plain dates remain `YYYY-MM-DD`.
- Keyboard grid navigation by day, week, month; announce the current month. Mark today's date and selected dates without relying on color alone.

### Chart

- Props: `type` (line/bar/donut/sparkline), `labels`, `series`, `format`, `loading`.
- Use `--chart-1` through `--chart-5`; do not cycle colors silently. Provide legend, hover/focus values and an accessible data table.
- Responsive width; heights 160px, 240px or 320px. Disable animation under reduced motion.

### EmptyState

- Props: `icon`, `title`, `description`, optional primary and secondary actions.
- Centered content, 24px mobile padding and 48px desktop padding. Distinguish initial empty data, filtered results, and permission-related states.

### Skeleton

- Props: `variant` (line/block/circle/table/form), `count`.
- Match final content dimensions to avoid layout shift. Decorative pieces are `aria-hidden`; the containing region sets `aria-busy="true"` and an accessible loading label.
- Pulse is disabled under reduced motion.

## Theme behavior

Skin, color mode and density are independent preferences:

| Preference | Values | Default | Storage key |
| --- | --- | --- | --- |
| Color mode | `system`, `light`, `dark` | `system` | `adminity.theme` |
| Skin | `sky`, `minimal`, `grafite` | `sky` | `adminity.skin` |
| Density | `comfortable`, `compact` | `comfortable` | `adminity.density` (preferred key when adding persistence) |

- Apply dark mode as class `dark` on `<html>`, skin as `data-skin`, and density as `data-density`.
- The existing application imports the three individual files through `web/src/styles/tokens.css`. Each file is scoped by `data-skin`; Sky also supplies defaults. `packages/tokens/skins/all-skins.css` is an equivalent combined bundle.
- Use `web/src/lib/prefs.ts` to change and persist color mode and skin.
- Changing skin changes colors, radii and shadows only; layout remains unchanged.
- Set control heights with `--control-height` (40px) in comfortable density and `--control-height-compact` (32px) in compact density.

### No flash of unstyled theme

The synchronous nonce-protected script in the `<head>` of `web/index.html` applies the saved theme, skin and locale before first paint. See [the tokens README](../packages/tokens/README.md) for the script. When adding persisted density, apply it in the same blocking script.

- Do not defer this script or turn it into a module.
- After hydration, preserve the attributes already on `<html>`.
- Listen to `prefers-color-scheme` changes and update immediately only when the mode is `system`. Synchronizing changes across tabs with the `storage` event is recommended.
- Apply changes without reloading.
- Storage failures must not prevent rendering.

## Verification

- Run `python3 packages/tokens/scripts/check-contrast.py`.
- Verify generated spacing with the UI8Kit spacing checks.
- Test keyboard navigation, the mobile Sheet below 1024px, cursor pagination, all three skins in both modes, and first paint with saved preferences.
- After UI changes, rebuild and commit `web/dist` as required by `AGENTS.md`.

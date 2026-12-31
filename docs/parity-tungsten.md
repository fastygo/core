# Parity: Adminity vs Tungsten

Tungsten reference: tungstengo/tungsten at bffb5eb. Status is one of: done, partial, stub, planned. A feature is done only when it covers the referenced Tungsten behavior.

Audited 2026-12-31: 58 features — 34 done, 22 partial, 1 stub, 1 planned.

| Feature | Tungsten reference | Adminity status | Commit |
| --- | --- | --- | --- |
| Single binary with embedded panel | README, admin embed | done | 64a6d78 |
| Resource lists generated from schema | admin resources | done (Entity v3 at runtime) | 64a6d78 |
| List search | admin list search | done | 64a6d78 |
| List sorting | admin list sort | done | b1af94d |
| List filters | admin filters | partial (exact filters pushed down to core. Remaining: Filters are exact matches or ranges; there is no dedicated substring filter for a single text field or shared-tag filter.) | b1af94d |
| List tabs | admin tabs | partial (tab counts and totals cover all filtered rows, including multi-page lists. Remaining: Tabs are grouped by the values of one tab field; custom tabs with null, inequality or range conditions are not supported.) | Phase 4 |
| Inline toggles | admin inline edit | done (boolean fields) | 64a6d78 |
| Column visibility | admin columns | done | 64a6d78 |
| Pagination | admin pagination | done (cursor/keyset API with First/Prev/Next) | b1af94d |
| Forms with validation | admin forms | done (schema validation, read-only 422 enforcement, tenant-validated media attachment and gallery fields, sections, tabs, wizards, repeaters, conditional fields) | R5 |
| Detail pages | admin detail | partial (edit controls are hidden for read-only fields; per-record history is shown. Remaining: No generic has-many list of related records.) | Phase 4 |
| Relation fields (belongs to, many to many) | admin relations | partial (Combobox asks the server with q, so matches beyond the first 50 options are found. Remaining: Fields support belongs-to and many-to-many relations; there is no generic has-many relation panel on generated detail pages.) | Phase 4 |
| Rich field types (rich text, dates, money, options) | admin fields | done (rich text buttons wrap selected text, money edited in major units, Markdown field/column with safe preview, repeaters, conditional fields) | Phase 4 |
| Media library and uploads | admin uploads | done (standalone library, tenant-validated media attachment fields, and multi-upload media galleries with lightbox) | Phase 4 |
| Trash and soft delete | admin trash | done (panel trash) | 64a6d78 |
| Bulk actions | admin bulk actions | partial (delete, restore, force delete. Remaining: Built-in delete, restore, force delete and update only; modules cannot register custom bulk actions.) | 64a6d78 |
| CSV export | admin export | partial (Remaining: Exports every schema field and loads all rows into memory rather than streaming only the visible columns.) | 64a6d78 |
| Excel export | admin export | partial (exports only the selected rows when rows are selected. Remaining: Exports all schema fields rather than following the visible columns.) | Phase 4 |
| Import | admin import | partial (CSV import with schema validation. Remaining: Valid rows are saved even when other rows fail; there is no dry run or all-or-nothing import.) | 4ed270b |
| Saved views | admin views | done (create, apply, delete per resource) | 4ed270b |
| Roles and permissions | admin roles | partial (role matrix and user role assignment. Remaining: Each user has one role; combining several roles and per-record permission rules are not supported.) | 64a6d78 |
| Sign-in | admin auth | partial (development login admin / admin@123, dev mode only. Remaining: Production sign-in is unavailable until Authfly is connected.) | 64a6d78 |
| Two-factor sign-in | admin 2FA | stub (deferred behind auth port until Authfly OIDC) | 64a6d78 |
| Impersonation | plugins/impersonation | done | 64a6d78 |
| Dashboards with charts | admin dashboard | done (stat cards, line chart, breakdown) | 64a6d78 |
| Global search (Ctrl+K) | admin search | done | 64a6d78 |
| Dark theme | admin theme | done (system, light, dark, no FOUC) | 64a6d78 |
| Skins | admin theme | done (Sky, Minimal, Grafite + comfortable/compact density) | d30ac9b |
| Mobile layout and menu | admin responsive | done (mobile Sheet below 1024px, Playwright verified) | 65071f9 |
| i18n (en, ru) | admin translations | done (en and ru across shell, lists, forms, media, profile, notifications) | 4ed270b |
| Strict CSP | admin security | done (per-request nonce) | 64a6d78 |
| Server-side rich text sanitizing | admin sanitizer | done | 64a6d78 |
| Upload content checks | admin uploads | partial (Remaining: Content is checked, but uploads are not limited per user by request rate or daily volume.) | 64a6d78 |
| Installer and CLI (make-user) | admin commands | partial (install, make-user, backup. Remaining: adminity:make-user assigns a role but cannot enable production sign-in until Authfly is connected.) | 64a6d78 |
| Queue monitor plugin | plugins | partial (Remaining: Shows pending count and failed jobs with individual retry; no running or delayed jobs, batch retry, deletion or scheduler history.) | 64a6d78 |
| System health plugin | plugins | partial (Remaining: No cache, queue or scheduler checks.) | 64a6d78 |
| Log viewer plugin | plugins | done (panel warnings and errors, and API responses with status 500 or higher, are written to the log) | Phase 4 |
| Backups plugin | plugins | partial (includes datasets, roles, users, activity, saved views, profiles, notifications and upload bytes; UI and API restore reapplies erasure tombstones and scrubs history PII; configurable retention by days. Remaining: Local storage only; daily backups require calling adminity:backup from an external scheduler.) | Phase 4 |
| Calendar plugin | plugins | partial (Remaining: Monthly calendar in UTC; no multi-day events or user-timezone placement.) | 64a6d78 |
| AI assistants over MCP | plugins | done (JSON-RPC MCP at POST /mcp via fastygo/server with panel session or scoped MCP API key bearer auth, RBAC, tenant and PII rules) | R5 |
| Plugin mechanism | plugins API | partial (external plugins appear in the menu and accept GET and POST. Remaining: External plugins only add a menu entry and HTTP handler; they have no unified registry for migrations, resources, widgets, themes or banners.) | Phase 4 |
| Notifications | admin notifications | done (created for CSV import and for record create, update, delete and restore) | Phase 4 |
| Profile and settings | admin profile | partial (displayed timestamps use the saved profile timezone. Remaining: Users cannot change their password from the profile, and changing the email does not ask for the current password.) | Phase 4 |
| Tenancy | admin tenancy | done (dataset & column scoping, desktop/mobile switcher, SQLite migration) | 75585c5 |
| Demo app | examples | done (CRM sales preset demo seeded in development) | 64a6d78 |
| Benchmark | benchmark | done (`go test ./panel -bench .`) | 5df2f61 |
| Password recovery | admin/reset.go | planned (no password forgot/reset flow; production sign-in waits for Authfly) | — |
| Password confirmation and idle handling | admin/docs/security.md, admin/idle.go | partial (server enforces recent confirmation for API keys, roles and users, backup restore, PII removal, bulk delete and settings; shared UI dialog, dedicated persisted rate limit, confirmations stored in the panel store, server-side idle timeout. Remaining: Password verification uses the auth provider; only the development login exists, so production confirmation waits for Authfly, including re-authentication for its OIDC sign-in.) | R5 |
| User dashboards | admin/dashboards.go | done (registered dashboards plus user-built and shared dashboards composed from RBAC- and tenant-checked widgets, with hardened money/PII aggregation and per-widget states) | Phase 4 |
| Custom pages | admin/pages.go | done (Panel.AddPage supports Markdown, widgets, tables and forms at /page/{slug} with RBAC checks and HTML sanitization) | Phase 4 |
| Record history (before/after) | admin/docs/events.md | done (before/after history for create, update and delete; PII fields store only `{field, changed: true}` with one-off scrub migration and mobile wrapping) | Phase 4 |
| MCP API keys | plugins/mcp/keys.go | done (scoped, SHA-256 hashed at rest, revocable, expiring, explicit pii.read scope only, secret shown once on creation, bearer auth on /mcp and UI management) | Phase 4 |
| Form sections, tabs, wizards and repeaters | admin/docs/forms.md | done (FieldPresentation supports sections, tabs, wizard steps, visibleWhen conditional fields and repeater sub-items) | Phase 4 |
| Custom row and header actions | admin/docs/actions.md | partial (Panel.AddAction supports RBAC-checked row and header actions with optional input modal forms and confirmation. Remaining: No conditional visibility, initialization from the current record or availability in trash.) | Phase 4 |
| Markdown fields and columns | admin/field/, admin/column/ | done (Markdown control with write/preview tabs and toolbar, safe HTML-escaped renderer in list and detail) | Phase 4 |
| Media galleries and private files | admin/docs/media.md | partial (tenant-validated multi-upload gallery field and column with thumbnail grid and lightbox dialog. Remaining: Files require sign-in and tenant-level media access; there is no per-field private setting that restricts a file to users who can see its record.) | Phase 4 |
| Translated content, RTL and additional languages | admin/docs/languages.md, admin/docs/tags-and-translations.md | partial (en and ru locales with automatic dir="rtl" layout support and translatable record fields. Remaining: Only en and ru are supported, as decided by the owner; additional interface languages cannot be registered.) | Phase 4 |
| Application settings | admin/settings.go | done (tenant-scoped app_settings table, Panel.AddSetting, admin GET/PATCH /api/settings, and /settings UI screen) | Phase 4 |

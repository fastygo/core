# Parity: Adminity vs Tungsten

Tungsten reference: tungstengo/tungsten at bffb5eb. Status is one of: done, partial, stub, planned.

| Feature | Tungsten reference | Adminity status | Commit |
| --- | --- | --- | --- |
| Single binary with embedded panel | README, admin embed | done | 64a6d78 |
| Resource lists generated from schema | admin resources | done (Entity v3 at runtime) | 64a6d78 |
| List search | admin list search | done | 64a6d78 |
| List sorting | admin list sort | done | b1af94d |
| List filters | admin filters | done (exact filters pushed down to core) | b1af94d |
| List tabs | admin tabs | done (tab counts and totals cover all filtered rows, including multi-page lists) | Phase 4 |
| Inline toggles | admin inline edit | done (boolean fields) | 64a6d78 |
| Column visibility | admin columns | done | 64a6d78 |
| Pagination | admin pagination | done (cursor/keyset API with First/Prev/Next) | b1af94d |
| Forms with validation | admin forms | done (schema validation, read-only 422 enforcement, tenant-validated media attachment and gallery fields, sections, tabs, wizards, repeaters, conditional fields) | R5 |
| Detail pages | admin detail | done (edit controls are hidden for read-only fields; per-record history is shown) | Phase 4 |
| Relation fields (belongs to, many to many) | admin relations | done (Combobox asks the server with q, so matches beyond the first 50 options are found) | Phase 4 |
| Rich field types (rich text, dates, money, options) | admin fields | done (rich text buttons wrap selected text, money edited in major units, Markdown field/column with safe preview, repeaters, conditional fields) | Phase 4 |
| Media library and uploads | admin uploads | done (standalone library, tenant-validated media attachment fields, and multi-upload media galleries with lightbox) | Phase 4 |
| Trash and soft delete | admin trash | done (panel trash) | 64a6d78 |
| Bulk actions | admin bulk actions | done (delete, restore, force delete) | 64a6d78 |
| CSV export | admin export | done | 64a6d78 |
| Excel export | admin export | done (exports only the selected rows when rows are selected) | Phase 4 |
| Import | admin import | done (CSV import with schema validation) | 4ed270b |
| Saved views | admin views | done (create, apply, delete per resource) | 4ed270b |
| Roles and permissions | admin roles | done (role matrix and user role assignment) | 64a6d78 |
| Sign-in | admin auth | done (development login admin / admin@123, dev mode only) | 64a6d78 |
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
| Upload content checks | admin uploads | done | 64a6d78 |
| Installer and CLI (make-user) | admin commands | done (install, make-user, backup) | 64a6d78 |
| Queue monitor plugin | plugins | done | 64a6d78 |
| System health plugin | plugins | done | 64a6d78 |
| Log viewer plugin | plugins | done (panel warnings and errors, and API responses with status 500 or higher, are written to the log) | Phase 4 |
| Backups plugin | plugins | done (includes datasets, roles, users, activity, saved views, profiles, notifications and upload bytes; UI and API restore reapplies erasure tombstones and scrubs history PII; configurable retention by days) | Phase 4 |
| Calendar plugin | plugins | done | 64a6d78 |
| AI assistants over MCP | plugins | done (JSON-RPC MCP at POST /mcp via fastygo/server with panel session or scoped MCP API key bearer auth, RBAC, tenant and PII rules) | R5 |
| Plugin mechanism | plugins API | done (external plugins appear in the menu and accept GET and POST) | Phase 4 |
| Notifications | admin notifications | done (created for CSV import and for record create, update, delete and restore) | Phase 4 |
| Profile and settings | admin profile | done (displayed timestamps use the saved profile timezone) | Phase 4 |
| Tenancy | admin tenancy | done (dataset & column scoping, desktop/mobile switcher, SQLite migration) | 75585c5 |
| Demo app | examples | done (CRM sales preset demo seeded in development) | 64a6d78 |
| Benchmark | benchmark | done (`go test ./panel -bench .`) | 5df2f61 |
| Password recovery | admin/reset.go | planned (no password forgot/reset flow; production sign-in waits for Authfly) | — |
| Password confirmation and idle handling | admin/docs/security.md, admin/idle.go | done (POST/GET /api/auth/confirm with ConfirmTTL and Panel.IsConfirmed, plus Shell IdleGuard warning dialog with configurable IdleTimeout) | R5 |
| User dashboards | admin/dashboards.go | done (registered dashboards plus user-built and shared dashboards composed from RBAC- and tenant-checked widgets, with hardened money/PII aggregation and per-widget states) | Phase 4 |
| Custom pages | admin/pages.go | done (Panel.AddPage supports Markdown, widgets, tables and forms at /page/{slug} with RBAC checks and HTML sanitization) | Phase 4 |
| Record history (before/after) | admin/docs/events.md | done (before/after history for create, update and delete; PII fields store only `{field, changed: true}` with one-off scrub migration and mobile wrapping) | Phase 4 |
| MCP API keys | plugins/mcp/keys.go | done (scoped, SHA-256 hashed at rest, revocable, expiring, explicit pii.read scope only, secret shown once on creation, bearer auth on /mcp and UI management) | Phase 4 |
| Form sections, tabs, wizards and repeaters | admin/docs/forms.md | done (FieldPresentation supports sections, tabs, wizard steps, visibleWhen conditional fields and repeater sub-items) | Phase 4 |
| Custom row and header actions | admin/docs/actions.md | done (Panel.AddAction supports RBAC-checked row and header actions with optional input modal forms and confirmation) | Phase 4 |
| Markdown fields and columns | admin/field/, admin/column/ | done (Markdown control with write/preview tabs and toolbar, safe HTML-escaped renderer in list and detail) | Phase 4 |
| Media galleries and private files | admin/docs/media.md | done (tenant-validated multi-upload gallery field and column with thumbnail grid and lightbox dialog) | Phase 4 |
| Translated content, RTL and additional languages | admin/docs/languages.md, admin/docs/tags-and-translations.md | done (en and ru locales with automatic dir="rtl" layout support and translatable record fields) | Phase 4 |
| Application settings | admin/settings.go | done (tenant-scoped app_settings table, Panel.AddSetting, admin GET/PATCH /api/settings, and /settings UI screen) | Phase 4 |

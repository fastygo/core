# Parity: Adminity vs Tungsten

Tungsten reference: tungstengo/tungsten at bffb5eb. Status is one of: done, partial, stub, planned.

| Feature | Tungsten reference | Adminity status | Commit |
| --- | --- | --- | --- |
| Single binary with embedded panel | README, admin embed | done | 64a6d78 |
| Resource lists generated from schema | admin resources | done (Entity v3 at runtime) | 64a6d78 |
| List search | admin list search | done | 64a6d78 |
| List sorting | admin list sort | done | b1af94d |
| List filters | admin filters | done (exact filters pushed down to core) | b1af94d |
| List tabs | admin tabs | partial (tabs and totals disappear on multi-page lists for string fields; only All remains) | 64a6d78 |
| Inline toggles | admin inline edit | done (boolean fields) | 64a6d78 |
| Column visibility | admin columns | done | 64a6d78 |
| Pagination | admin pagination | done (cursor/keyset API with First/Prev/Next) | b1af94d |
| Forms with validation | admin forms | partial (writes to read-only CRM fields are silently ignored with 200; forms have no file attachment field) | 0927e1f |
| Detail pages | admin detail | partial (editable controls are shown for read-only CRM fields; server silently ignores those writes) | 64a6d78 |
| Relation fields (belongs to, many to many) | admin relations | partial (Combobox filters only the first 50 loaded options; server-side q search is unused) | 65071f9 |
| Rich field types (rich text, dates, money, options) | admin fields | partial (rich text buttons append fixed markup; money is displayed divided by 100 but edited as the raw number) | 65071f9 |
| Media library and uploads | admin uploads | partial (standalone library, but no media field in forms) | 4ed270b |
| Trash and soft delete | admin trash | done (panel trash) | 64a6d78 |
| Bulk actions | admin bulk actions | done (delete, restore, force delete) | 64a6d78 |
| CSV export | admin export | done | 64a6d78 |
| Excel export | admin export | partial (ignores selected rows and exports all filtered rows) | 4ed270b |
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
| Log viewer plugin | plugins | partial (WriteLog is never called, so the log is always empty) | 64a6d78 |
| Backups plugin | plugins | partial (dataset snapshots only; excludes panel.db and uploads) | 64a6d78 |
| Calendar plugin | plugins | done | 64a6d78 |
| AI assistants over MCP | plugins | partial (session-only POST endpoint with two read tools; no panel JSON-RPC MCP endpoint, and advertised /mcp returns 404) | 4ed270b |
| Plugin mechanism | plugins API | partial (external plugins are missing from the menu and their route accepts only GET) | 4ed270b |
| Notifications | admin notifications | partial (created automatically only after CSV import) | 4ed270b |
| Profile and settings | admin profile | partial (saved timezone is not applied; dates use the browser timezone) | 4ed270b |
| Tenancy | admin tenancy | done (dataset & column scoping, desktop/mobile switcher, SQLite migration) | 75585c5 |
| Demo app | examples | done (CRM sales preset demo seeded in development) | 64a6d78 |
| Benchmark | benchmark | done (`go test ./panel -bench .`) | 5df2f61 |
| Password recovery | admin/reset.go | planned (no password forgot/reset flow; production sign-in waits for Authfly) | — |
| Password confirmation and idle handling | admin/docs/security.md, admin/idle.go | planned (no password re-confirmation for sensitive actions or idle warning) | — |
| User dashboards | admin/dashboards.go | planned (only the built-in dashboard; no user-built shared dashboards) | — |
| Custom pages | admin/pages.go | planned (no widget, Markdown, table and form pages at custom URLs) | — |
| Record history (before/after) | admin/docs/events.md | planned (global activity feed only; no per-record before/after history) | — |
| MCP API keys | plugins/mcp/keys.go | planned (no creation, expiration or revocation of MCP keys) | — |
| Form sections, tabs, wizards and repeaters | admin/docs/forms.md | planned (no verified equivalent for sectioned forms, wizard steps, conditional fields or repeaters) | — |
| Custom row and header actions | admin/docs/actions.md | planned (built-in actions only; no verified declarative custom actions with input forms) | — |
| Markdown fields and columns | admin/field/, admin/column/ | planned (no Markdown field or column) | — |
| Media galleries and private files | admin/docs/media.md | planned (no gallery field or lightbox) | — |
| Translated content, RTL and additional languages | admin/docs/languages.md, admin/docs/tags-and-translations.md | partial (interface in en and ru only; no RTL or translated record content) | — |
| Application settings | admin/settings.go | planned (profile settings only; no app-wide settings form) | — |

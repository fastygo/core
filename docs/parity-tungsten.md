# Parity: Adminity vs Tungsten

Tungsten reference: tungstengo/tungsten at bffb5eb. Status is one of: done, partial, stub, planned. A feature is done only when it covers the referenced Tungsten behavior.

Audited 2027-01-01 (Auth epic A3.1 + A5 + social sign-in): 59 features — 59 done, 0 partial, 0 stub, 0 planned.

| Feature | Tungsten reference | Adminity status | Commit |
| --- | --- | --- | --- |
| Single binary with embedded panel | README, admin embed | done | 64a6d78 |
| Resource lists generated from schema | admin resources | done (Entity v3 at runtime) | 64a6d78 |
| List search | admin list search | done | 64a6d78 |
| List sorting | admin list sort | done | b1af94d |
| List filters | admin filters | done (SQL predicates via fastygo/server: eq, Unicode case-insensitive contains with literal %/_, in, hasAny JSON-array tags, inclusive-to-exclusive range; PII filter 403 guard and UI hiding) | 9e178a9 |
| List tabs | admin tabs | done (tab counts/totals cover all filtered rows; Panel.AddTabs supports custom Where/WhereNot/WhereNull/WhereNotNull/WhereGe/WhereLe/WhereGt/WhereLt conditions and hides PII-field tabs without pii grant) | ef34761 |
| Inline toggles | admin inline edit | done (boolean fields) | 64a6d78 |
| Column visibility | admin columns | done | 64a6d78 |
| Pagination | admin pagination | done (cursor/keyset API with First/Prev/Next) | b1af94d |
| Forms with validation | admin forms | done (schema validation, read-only 422 enforcement, tenant-validated media attachment and gallery fields, sections, tabs, wizards, repeaters, conditional fields) | R5 |
| Detail pages | admin detail | done (read-only edit hiding, per-record history, and reusable RelatedRecords has-many panel on runtime and generated detail pages) | 84002cb |
| Relation fields (belongs to, many to many) | admin relations | done (server-queried combobox plus generic RelatedRecords has-many panel wired in svelte-emitter for generated detail pages) | 84002cb |
| Rich field types (rich text, dates, money, options) | admin fields | done (rich text buttons wrap selected text, money edited in major units, Markdown field/column with safe preview, repeaters, conditional fields) | Phase 4 |
| Media library and uploads | admin uploads | done (standalone library, tenant-validated media attachment fields, and multi-upload media galleries with lightbox) | Phase 4 |
| Trash and soft delete | admin trash | done (panel trash) | 64a6d78 |
| Bulk actions | admin bulk actions | done (built-in delete/restore/forceDelete/update plus custom bulk actions via Panel.AddAction Scope: bulk, AlsoRow, InTrash, and modal input forms) | ef34761 |
| CSV export | admin export | done (streamed via fastygo/server StreamRecords cursor iterator with visible-column ?columns=... selection, SQL predicates, tenant/record-policy/PII checks) | 9e178a9 |
| Excel export | admin export | done (selected rows, visible-column ?columns=... selection, and StreamRecords query pushdown) | 9e178a9 |
| Import | admin import | done (CSV import with schema validation, dryRun=1 validation preview, and atomic=1 all-or-nothing rollback mode) | ef34761 |
| Saved views | admin views | done (create, apply, delete per resource) | 4ed270b |
| Roles and permissions | admin roles | done (role matrix, multi-role assignment per user with union of grants, and per-record policies via Panel.AddRecordPolicy) | 84002cb |
| Sign-in | admin auth | done (Laravel Go database sessions, bcrypt passwords, remember-me cookies via fastygo/auth over Entity v3 users; dev admin seeded only in dev mode) | 1174bda |
| Two-factor sign-in | admin 2FA | done (TOTP QR SVG + manual secret setup, confirmation, login challenge, 8 single-use recovery codes, regenerate & disable behind password confirmation) | 1174bda |
| Social sign-in and connected accounts | admin auth | done (providers from auth.config.json social.providers with credentials read from named environment variables; sign-in only for previously linked users, with two-factor challenge; profile connect behind password confirmation, disconnect, and linked provider display) | Auth epic |
| Impersonation | plugins/impersonation | done | 64a6d78 |
| Dashboards with charts | admin dashboard | done (stat cards, line chart, breakdown) | 64a6d78 |
| Global search (Ctrl+K) | admin search | done | 64a6d78 |
| Dark theme | admin theme | done (system, light, dark, no FOUC) | 64a6d78 |
| Skins | admin theme | done (Sky, Minimal, Grafite + comfortable/compact density) | d30ac9b |
| Mobile layout and menu | admin responsive | done (mobile Sheet below 1024px, Playwright verified) | 65071f9 |
| i18n (en, ru) | admin translations | done (en and ru across shell, lists, forms, media, profile, notifications) | 4ed270b |
| Strict CSP | admin security | done (per-request nonce) | 64a6d78 |
| Server-side rich text sanitizing | admin sanitizer | done | 64a6d78 |
| Upload content checks | admin uploads | done (content checks plus per-user 60/min rate limit and 500 MB/day volume quota returning HTTP 429) | 84002cb |
| Installer and CLI (make-user) | admin commands | done (install, backup, and adminity:make-user creating/updating real Entity v3 users with --email, --username, --name, --password, --role for production sign-in) | 1174bda |
| Queue monitor plugin | plugins | done (pending, running, delayed jobs, failed jobs with individual and batch retry-all, job deletion, and scheduler history) | R7 |
| System health plugin | plugins | done (Database, Panel store, Disk, Production settings, Cache, Queue, and Scheduler checks) | R7 |
| Log viewer plugin | plugins | done (panel warnings and errors, and API responses with status 500 or higher, are written to the log) | Phase 4 |
| Backups plugin | plugins | done (full backup/restore with erasure tombstones, PII scrub, retention, built-in daily UTC scheduler StartBackupScheduler, and optional remote storage adapter Config.RemoteBackups) | R7 |
| Calendar plugin | plugins | done (SQL range-queried monthly calendar with multi-day events and user-timezone day placement) | 9e178a9 |
| AI assistants over MCP | plugins | done (JSON-RPC MCP at POST /mcp via fastygo/server with panel session or scoped MCP API key bearer auth, RBAC, tenant and PII rules) | R5 |
| Plugin mechanism | plugins API | done (unified Panel.Use(PanelPlugin) registry for migrations, HTTP handlers, actions, tabs, dashboards, pages, themes, banners, locales, and settings) | R7 |
| Notifications | admin notifications | done (created for CSV import and for record create, update, delete and restore) | Phase 4 |
| Profile and settings | admin profile | done (saved profile timezone, working password change, email change, and 2FA management backed by fastygo/auth and Laravel Go) | 1174bda |
| Tenancy | admin tenancy | done (dataset & column scoping, desktop/mobile switcher, SQLite migration) | 75585c5 |
| Demo app | examples | done (CRM sales preset demo seeded in development) | 64a6d78 |
| Benchmark | benchmark | done (`go test ./panel -bench .`) | 5df2f61 |
| Password recovery | admin/reset.go | done (forgot-password + signed reset-password email link flow via Laravel Go auth.SendResetLink / auth.ResetPassword and UI screens) | 1174bda |
| Password confirmation and idle handling | admin/docs/security.md, admin/idle.go | done (fastygo/auth password confirmation + Laravel Go rate limiting for sensitive actions; server-side idle timeout logs out and invalidates remember-me cookies) | 1174bda |
| User dashboards | admin/dashboards.go | done (registered dashboards plus user-built and shared dashboards composed from RBAC- and tenant-checked widgets, with hardened money/PII aggregation and per-widget states) | Phase 4 |
| Custom pages | admin/pages.go | done (Panel.AddPage supports Markdown, widgets, tables and forms at /page/{slug} with RBAC checks and HTML sanitization) | Phase 4 |
| Record history (before/after) | admin/docs/events.md | done (before/after history for create, update and delete; PII fields store only `{field, changed: true}` with one-off scrub migration and mobile wrapping) | Phase 4 |
| MCP API keys | plugins/mcp/keys.go | done (fastygo/auth TokenGuard over Entity v3 api_tokens: fgk_ prefix, SHA-256 hashed at rest, tenant_id, revoked_at, expiring, explicit pii.read/dataset scopes, bearer auth on /mcp and UI management) | 1174bda |
| Form sections, tabs, wizards and repeaters | admin/docs/forms.md | done (FieldPresentation supports sections, tabs, wizard steps, visibleWhen conditional fields and repeater sub-items) | Phase 4 |
| Custom row and header actions | admin/docs/actions.md | done (Panel.AddAction with When/WhenNot conditions, FromRecord prefill and readonly field stripping, InTrash, and Scope: bulk with AlsoRow) | ef34761 |
| Markdown fields and columns | admin/field/, admin/column/ | done (Markdown control with write/preview tabs and toolbar, safe HTML-escaped renderer in list and detail) | Phase 4 |
| Media galleries and private files | admin/docs/media.md | done (tenant-validated galleries with lightbox plus per-field Private: true / Panel.SetFieldPrivate restricting GET /api/uploads/{digest} to users who can view an owning record) | 84002cb |
| Translated content, RTL and additional languages | admin/docs/languages.md, admin/docs/tags-and-translations.md | done (ships en and ru only per owner decision, automatic RTL layout, translatable fields, plus Panel.AddLocale runtime registration for extra interface languages) | R7 |
| Application settings | admin/settings.go | done (tenant-scoped app_settings table, Panel.AddSetting, admin GET/PATCH /api/settings, and /settings UI screen) | Phase 4 |
| Auth constructor (temporary) | fastygo/auth config and export | temporary (admin-only /auth-constructor section: schema-driven auth.config.json form stored per tenant in app_settings, validation, export preview with manifest SHA-256 values, and zip download; export bytes match export.Build and config.Marshal. Saving applies the configuration to that tenant's runtime immediately. For a saved config, the export is byte-identical to fastygo-auth export. When no config is saved, the constructor and its exports return the panel's own AdminitY defaults, the same defaults the runtime uses, rather than the fastygo/auth library defaults) | Auth constructor |

## Per-tenant social sign-in

Each tenant's saved auth constructor configuration selects its social.providers and social.linkByVerifiedEmail. A tenant without a saved configuration uses the static providers from auth.config.json and never links accounts by email (linkByVerifiedEmail: false). Tenants can enable linking by verified email only in their own saved constructor configuration.

Social callbacks are bound to the tenant resolved by the panel (Hooks.TenantFor), even when several tenants share one Host. A callback in another tenant is rejected with social_invalid_state. Leave redirectUrl empty to use /auth/{provider}/callback, or set it to {prefix}/api/auth/social/{provider}/callback. Both routes serve every provider without a restart. Other custom callback paths are mounted when the application starts; tenant configurations cannot use reserved panel API paths.

At startup, the application registers the static custom OIDC providers together with the custom OIDC providers saved by all tenants. Laravel Go v0.7.0 registers custom providers only at startup, so adding a custom OIDC provider or changing its endpoints, issuer or scopes requires a restart. The auth constructor shows a warning for these providers, and they stay hidden until the restart. Google, GitHub and Microsoft, as well as changes to credentials or the standard callback routes of a registered provider, apply immediately. Static providers take precedence, followed by tenant providers in tenant ID order. If two custom OIDC providers have the same name but different endpoints, only the first is registered; use distinct names for such tenants. A tenant-only custom provider with missing credentials is logged and skipped at startup. Hosts that register social providers before creating the panel can load the same set with panel.TenantSocialAuth; after creating the panel, use Panel.Social().

### Credentials and endpoints of tenant providers
Every social provider, whether configured by the operator in auth.config.json or added in the auth constructor, must use clientIdEnv and clientSecretEnv names that start with FASTYGO_AUTH_SOCIAL_ followed by a name (use uppercase letters, digits or underscores), for example FASTYGO_AUTH_SOCIAL_GOOGLE_CLIENT_ID and FASTYGO_AUTH_SOCIAL_GOOGLE_CLIENT_SECRET. Set only OAuth credentials in variables with this prefix. To separate tenants, the operator can give each tenant distinct variables, for example FASTYGO_AUTH_SOCIAL_ACME_GOOGLE_CLIENT_SECRET; the panel itself enforces the common prefix only.

Custom OIDC authorizeUrl, tokenUrl and userinfoUrl values must be HTTPS URLs without a username or password. In development and test mode only, HTTP is also allowed for localhost, 127.0.0.1 and ::1, so a local fake provider can be used. An operator auth.config.json with an HTTP endpoint is rejected outside development. In development, the constructor export also allows these loopback HTTP endpoints and matches fastygo-auth export --allow-loopback-http; the exported application uses the same option. Without that option, both require HTTPS.

These rules are enforced by github.com/fastygo/auth; the panel enables its loopback HTTP option only in development and test mode. The constructor rejects violations on validation and saving and identifies the invalid field. Previously saved tenant providers that fail any provider validation, including later duplicates of a provider name, are not registered at startup, are ignored at runtime and are omitted from the constructor, while the rest of the saved configuration remains in effect. Credential lookup refuses environment variables outside the allowed namespace.

Breaking change: rename social credential environment variables before upgrading. An operator auth.config.json that still uses an old name, such as AUTHFLY_CLIENT_ID or AUTHFLY_CLIENT_SECRET, is rejected and the application does not start. Create the same credentials under the prefixed names, such as FASTYGO_AUTH_SOCIAL_AUTHFLY_CLIENT_ID and FASTYGO_AUTH_SOCIAL_AUTHFLY_CLIENT_SECRET. Update clientIdEnv and clientSecretEnv in auth.config.json and update the variable names in deployment, CI and test settings. Removed tenant providers must be added again in the auth constructor with the new names. Restart the application, then remove the old environment variables. Embedded hosts that use HTTP loopback providers in development must pass true as the optional last argument to panel.NewSocialAuth and panel.LoadSocialAuth.

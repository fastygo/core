import { api, base, beginTenantTransition, endTenantTransition, setCsrf, setTenantReads, type Resource } from "./api";
import { navigate } from "./router.svelte";
import { detectLocale, isRTL, translate, type Locale } from "./i18n";

export type Plugin = { name: string; label: string; icon: string; superOnly: boolean; external?: boolean };
export type Tenant = { id: string; name: string };
export type TenancyInfo = { label?: string; current: Tenant; tenants: Tenant[] };
export type Me = { user: { id: string; username: string; name: string; role: string }; csrf: string; impersonator: string; can: Record<string, string[]> };

export const app = $state({
  ready: false,
  me: null as Me | null,
  brand: "Adminity",
  dev: false,
  resources: [] as Resource[],
  plugins: [] as Plugin[],
  trash: {} as Record<string, number>,
  tenancy: null as TenancyInfo | null,
  tenantSeq: 0,
  tenantSwitching: false,
  locale: detectLocale() as Locale,
  timezone: "UTC",
  toasts: [] as { id: number; text: string; error: boolean }[],
});

export function t(k: string): string {
  return translate(app.locale, k);
}

export function applyDir(l: Locale) {
  if (typeof document !== "undefined") {
    document.documentElement.lang = l;
    document.documentElement.dir = isRTL(l) ? "rtl" : "ltr";
    if (l === "ar") loadArabicFont();
  }
}

// IBM Plex Sans Arabic is fetched only for the Arabic locale.
let arabicFontRequested = false;
function loadArabicFont() {
  if (arabicFontRequested || typeof document === "undefined") return;
  arabicFontRequested = true;
  void import("@fastygo/core-fonts/ibm-plex-sans-arabic.css");
}
applyDir(app.locale);

export function setLocale(l: Locale) {
  app.locale = l;
  try { localStorage.setItem("adminity.locale", l); } catch {}
  applyDir(l);
}

let seq = 0;
export function toast(text: string, error = false) {
  const id = ++seq;
  app.toasts.push({ id, text, error });
  setTimeout(() => (app.toasts = app.toasts.filter((x) => x.id !== id)), 4000);
}

export function can(resourceKey: string, op: string): boolean {
  return !!app.me?.can[resourceKey]?.includes(op);
}

export async function loadMe(): Promise<boolean> {
  try {
    const me = await api<Me>("/auth/me");
    setCsrf(me.csrf);
    app.me = me;
    return true;
  } catch {
    app.me = null;
    return false;
  }
}

type Meta = { brand: string; dev: boolean; resources: Resource[]; plugins: Plugin[]; trash: Record<string, number>; tenancy?: TenancyInfo | null; me: Me; timezone?: string };

function applyMeta(m: Meta) {
  setTenantReads(m.tenancy?.current.id ?? "");
  app.brand = m.brand;
  app.dev = m.dev;
  app.resources = m.resources ?? [];
  app.plugins = m.plugins ?? [];
  app.trash = m.trash ?? {};
  app.tenancy = m.tenancy ?? null;
  app.me = m.me;
  app.timezone = m.timezone || "UTC";
  setCsrf(m.me.csrf);
}

export async function loadMeta() {
  applyMeta(await api<Meta>("/meta", { independent: true }));
}

export async function switchTenant(id: string) {
  if (app.tenantSwitching) return;
  const previous = app.tenancy?.current.id;
  app.tenantSwitching = true;
  try {
    await api("/tenant", { method: "POST", json: { id } });
    let next: Meta;
    try {
      next = await api<Meta>("/meta", { independent: true });
      if (next.tenancy?.current.id !== id) throw new Error(t("workspaceSwitchFailed"));
    } catch (err) {
      if (previous) {
        try {
          await api("/tenant", { method: "POST", json: { id: previous } });
        } catch {
          // Refresh from the server if the rollback itself fails, so the page never shows a mismatched tenant.
          window.location.assign(base + "/");
        }
      }
      throw err;
    }
    beginTenantTransition();
    try {
      navigate("/");
      endTenantTransition();
      applyMeta(next);
      app.tenantSeq += 1;
    } finally {
      endTenantTransition();
    }
  } finally {
    app.tenantSwitching = false;
  }
}

export function findResource(dataset: string, collection: string): Resource | undefined {
  return app.resources.find((r) => r.dataset === dataset && r.collection === collection);
}

/** Format a timestamp in the profile timezone. */
export function formatDateTime(v: unknown, locale: string, opts: Intl.DateTimeFormatOptions = {}): string {
  const d = v instanceof Date ? v : new Date(String(v));
  if (Number.isNaN(d.getTime())) return String(v ?? "");
  try {
    return d.toLocaleString(locale, { ...opts, timeZone: app.timezone });
  } catch {
    return d.toLocaleString(locale, opts);
  }
}

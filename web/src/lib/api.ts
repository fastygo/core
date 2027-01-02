// API client for the Adminity panel API. The server sets <base> to the full panel path (/admin by default).
function panelBase(): string {
  const href = document.querySelector("base[href]")?.getAttribute("href");
  if (href != null) {
    return new URL(href, location.href).pathname.replace(/\/+$/, "");
  }
  // Vite development server and tests may load the client without a base element.
  return "/" + (location.pathname.split("/")[1] || "admin");
}
export const base = panelBase();

export class ApiError extends Error {
  status: number;
  code: string;
  fields: Record<string, string>;
  constructor(status: number, code: string, message: string, fields: Record<string, string> = {}) {
    super(message);
    this.status = status;
    this.code = code;
    this.fields = fields;
  }
}

let csrf = "";
export function setCsrf(token: string) {
  csrf = token;
}

let readController = new AbortController();
let transition = false;
let displayedTenant = "";

export function displayedTenantId() {
  return displayedTenant;
}

// After a reload caused by a stale page, show why the page was reloaded.
export const staleNoticeKey = "adminity.staleNotice";

function reloadWithNotice(key: string) {
  try {
    sessionStorage.setItem(staleNoticeKey, key);
  } catch {
    // Storage may be unavailable; the reload still discards the stale page.
  }
  window.location.reload();
}

export function setTenantReads(tenant: string) {
  displayedTenant = tenant;
}

// Hold page reads while the server changes tenants, then discard the old tenant's reads.
export function beginTenantTransition() {
  transition = true;
  readController.abort();
  readController = new AbortController();
}

export function endTenantTransition() {
  transition = false;
}

// The shell registers a dialog that confirms the password and reports whether it succeeded.
let confirmationPrompt: (() => Promise<boolean>) | null = null;
let pendingConfirmation: Promise<boolean> | null = null;
let confirmationRevision = 0;

export function setConfirmationPrompt(prompt: (() => Promise<boolean>) | null) {
  confirmationPrompt = prompt;
}

export async function api<T = any>(path: string, init: RequestInit & { json?: unknown; independent?: boolean } = {}): Promise<T> {
  const revision = confirmationRevision;
  const tenant = displayedTenant;
  const session = csrf;
  const changed = () => transition || tenant !== displayedTenant || session !== csrf;
  try {
    return await sendApi<T>(path, init);
  } catch (err) {
    if (!(err instanceof ApiError) || err.code !== "password_confirmation_required" || !confirmationPrompt || path.startsWith("/auth/")) {
      throw err;
    }
    if (changed()) throw err;
    if (revision !== confirmationRevision) return sendApi<T>(path, init);
    if (!pendingConfirmation) {
      pendingConfirmation = confirmationPrompt().then((ok) => {
        if (ok) confirmationRevision++;
        return ok;
      }).finally(() => {
        pendingConfirmation = null;
      });
    }
    if (!(await pendingConfirmation)) throw err;
    if (init.signal?.aborted || changed()) throw err;
    return sendApi<T>(path, init);
  }
}

async function sendApi<T = any>(path: string, init: RequestInit & { json?: unknown; independent?: boolean } = {}): Promise<T> {
  const headers = new Headers(init.headers);
  let body = init.body;
  if (init.json !== undefined) {
    headers.set("Content-Type", "application/json");
    body = JSON.stringify(init.json);
  }
  if (init.method && init.method !== "GET") {
    headers.set("X-CSRF-Token", csrf);
    // Writes name the tenant this page was rendered for; the server answers 409 tenant_changed
    // when the session has since switched to another organization.
    if (displayedTenant && !headers.has("X-Adminity-Tenant")) headers.set("X-Adminity-Tenant", displayedTenant);
  }
  const { independent, ...request } = init;
  delete (request as { json?: unknown }).json;
  const tracked = (!init.method || init.method === "GET") && !independent && !path.startsWith("/auth/");
  const controller = readController;
  let signal = init.signal;
  if (tracked) {
    // The old page is about to be replaced; never let it show a stale error.
    if (transition) return new Promise<T>(() => {});
    signal = init.signal ? AbortSignal.any([init.signal, controller.signal]) : controller.signal;
    if (displayedTenant) headers.set("X-Adminity-Tenant", displayedTenant);
  }
  const res = await fetch(base + "/api" + path, { ...request, headers, body, credentials: "same-origin", signal }).catch((err) => {
    if (tracked && controller.signal.aborted) return new Promise<Response>(() => {});
    throw err;
  });
  const type = res.headers.get("Content-Type") || "";
  const data = await (type.includes("json") ? res.json() : res.text()).catch((err) => {
    if (tracked && controller.signal.aborted) return new Promise<never>(() => {});
    throw err;
  });
  if (tracked && controller.signal.aborted) return new Promise<T>(() => {});
  if (!res.ok) {
    const e = (data && data.error) || {};
    if (res.status === 409 && e.code === "tenant_changed") {
      reloadWithNotice("tenantChangedReload");
      return new Promise<T>(() => {});
    }
    if (res.status === 401 && !path.startsWith("/auth/")) window.dispatchEvent(new Event("adminity:unauthenticated"));
    throw new ApiError(res.status, e.code || "error", e.message || res.statusText, e.fields || {});
  }
  return data as T;
}

export async function download(path: string, filename: string) {
  const res = await fetch(base + "/api" + path, { credentials: "same-origin" });
  if (!res.ok) throw new ApiError(res.status, "error", res.statusText);
  const url = URL.createObjectURL(await res.blob());
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}

export type FieldCondition = { field: string; equals?: unknown; notEquals?: unknown };
export type RepeaterField = { name: string; label: string; type?: string; options?: string[] };
export type FormSection = { id: string; title: string; description?: string; fields?: string[] };
export type Field = {
  name: string; label: string; type: string; control: string; column: string;
  required: boolean; pii: boolean; options?: string[]; target?: string; sortable: boolean; readonly?: boolean; filterable?: boolean; filterOrder?: number; filterChoices?: string[]; format?: "date" | "datetime" | "money"; currencyField?: string;
  section?: string; step?: number; visibleWhen?: FieldCondition; repeaterFields?: RepeaterField[]; translatable?: boolean;
  attributeSets?: AttributeSet[]; attributeSetField?: string;
  hasDefault?: boolean; default?: any;
};
export type Attribute = {
  name: string; label: string; type: string; required?: boolean; nullable?: boolean; default?: any;
  minLength?: number; maxLength?: number; minimum?: number; maximum?: number; currency?: string; options?: string[];
};
export type AttributeSet = { name: string; title?: string; attributes: Attribute[] };
export type ActionField = { name: string; label: string; type?: string; required?: boolean; readonly?: boolean; default?: any; options?: string[] };
export type ResourceAction = { name: string; label: string; scope: "row" | "header" | "bulk"; alsoRow?: boolean; tone?: string; confirm?: string; fields?: ActionField[]; when?: Record<string, string[]>; whenNot?: Record<string, string[]>; fromRecord?: boolean; inTrash?: boolean };
export type Resource = {
  dataset: string; collection: string; label: string; singular: string; icon: string;
  titleField: string; tabField?: string; fields: Field[]; readonly?: boolean;
  formLayout?: "sections" | "tabs" | "wizard"; formSections?: FormSection[]; actions?: ResourceAction[];
};

export function localizedValue(v: unknown, locale: string): string {
  if (v === null || v === undefined) return "";
  if (typeof v === "object" && !Array.isArray(v)) {
    const m = v as Record<string, unknown>;
    const pick = m[locale] ?? m.en ?? Object.values(m).find((x) => typeof x === "string" && x);
    return pick === undefined || pick === null ? "" : String(pick);
  }
  return String(v);
}

// Safe pure-TS Markdown renderer: escapes all HTML first, allows only basic formatting and safe links.
export function renderMarkdown(md: string): string {
  if (!md || !md.trim()) return "";
  const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  const inline = (s: string) => {
    let out = esc(s);
    out = out.replace(/`([^`]+)`/g, "<code>$1</code>");
    out = out.replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>");
    out = out.replace(/\*([^*]+)\*/g, "<em>$1</em>");
    out = out.replace(/\[([^\]]+)\]\(([^)]+)\)/g, (_, label, url) => {
      const u = String(url).trim();
      if (/^(https?:\/\/|\/)/i.test(u)) return `<a href="${u}" target="_blank" rel="noopener noreferrer">${label}</a>`;
      return label;
    });
    return out;
  };
  const parts: string[] = [];
  let inList = false;
  const closeList = () => { if (inList) { parts.push("</ul>"); inList = false; } };
  for (const raw of md.replace(/\r\n/g, "\n").split("\n")) {
    const line = raw.trim();
    if (!line) { closeList(); continue; }
    if (line.startsWith("### ")) { closeList(); parts.push("<h3>" + inline(line.slice(4)) + "</h3>"); }
    else if (line.startsWith("## ")) { closeList(); parts.push("<h2>" + inline(line.slice(3)) + "</h2>"); }
    else if (line.startsWith("# ")) { closeList(); parts.push("<h1>" + inline(line.slice(2)) + "</h1>"); }
    else if (line.startsWith("- ") || line.startsWith("* ")) {
      if (!inList) { parts.push("<ul>"); inList = true; }
      parts.push("<li>" + inline(line.slice(2)) + "</li>");
    } else { closeList(); parts.push("<p>" + inline(line) + "</p>"); }
  }
  closeList();
  return parts.join("");
}
export type Row = {
  id: string; version: number; data: Record<string, any>; createdAt: string; updatedAt: string;
  deletedAt?: string; deletedBy?: string;
};
export const key = (r: Resource) => r.dataset + "/" + r.collection;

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

export async function api<T = any>(path: string, init: RequestInit & { json?: unknown; independent?: boolean } = {}): Promise<T> {
  const headers = new Headers(init.headers);
  let body = init.body;
  if (init.json !== undefined) {
    headers.set("Content-Type", "application/json");
    body = JSON.stringify(init.json);
  }
  if (init.method && init.method !== "GET") headers.set("X-CSRF-Token", csrf);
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

export type Field = {
  name: string; label: string; type: string; control: string; column: string;
  required: boolean; pii: boolean; options?: string[]; target?: string; sortable: boolean; readonly?: boolean; filterable?: boolean; filterOrder?: number; filterChoices?: string[]; format?: "date" | "datetime" | "money"; currencyField?: string;
};
export type Resource = {
  dataset: string; collection: string; label: string; singular: string; icon: string;
  titleField: string; tabField?: string; fields: Field[]; readonly?: boolean;
};
export type Row = {
  id: string; version: number; data: Record<string, any>; createdAt: string; updatedAt: string;
  deletedAt?: string; deletedBy?: string;
};
export const key = (r: Resource) => r.dataset + "/" + r.collection;

// Domain-neutral runtime for screens compiled by tools/compose.
import type { Component } from "svelte";
import { api, download } from "./api";
import { href } from "./router.svelte";
import { app, t, toast, formatDateTime } from "./state.svelte";
import { formatMoney } from "./money";
import { isDateOnly } from "./temporal";

declare const __ADMINITY_GENERATED_SCREENS__: boolean | undefined;

export function generatedScreensEnabled(search: string = typeof location !== "undefined" ? location.search : ""): boolean {
  const sp = new URLSearchParams(search);
  if (sp.get("gen") === "0") return false;
  if (sp.get("gen") === "1") return true;
  void __ADMINITY_GENERATED_SCREENS__;
  // Generated screens are the default; ?gen=0 falls back to the handwritten screen.
  return true;
}

export interface SpecRoute {
  id: string;
  route: string;
  component: Component<{ routeParams?: Record<string, string> }>;
}

export function matchSpecRoute(
  path: string,
  routes: SpecRoute[],
): { route: SpecRoute; params: Record<string, string> } | null {
  const [rawPath, qs = ""] = path.split("?");
  if (new URLSearchParams(qs).get("trash") === "1") return null;
  const clean = rawPath.replace(/\/+$/, "") || "/";
  const segs = clean.split("/").filter(Boolean).map(decodeURIComponent);
  let best: { route: SpecRoute; params: Record<string, string>; score: number } | null = null;
  for (const r of routes) {
    const rSegs = r.route.replace(/\/+$/, "").split("/").filter(Boolean);
    if (rSegs.length !== segs.length) continue;
    const params: Record<string, string> = {};
    let ok = true;
    let score = 0;
    for (let i = 0; i < rSegs.length; i++) {
      if (rSegs[i].startsWith(":")) {
        if (rSegs[i] === ":id" && segs[i] === "new") { ok = false; break; }
        params[rSegs[i].slice(1)] = segs[i];
      } else if (rSegs[i] === segs[i]) {
        score += 10 + (i === rSegs.length - 1 ? 5 : 0);
      } else {
        ok = false;
        break;
      }
    }
    if (ok && (!best || score > best.score)) best = { route: r, params, score };
  }
  return best ? { route: best.route, params: best.params } : null;
}

export function specHref(route: string, params: Record<string, any> = {}): string {
  let target = route;
  const query = new URLSearchParams();
  for (const [k, v] of Object.entries(params ?? {})) {
    if (v === undefined || v === null || v === "") continue;
    if (target.includes(":" + k)) target = target.replace(":" + k, encodeURIComponent(String(v)));
    else query.set(k, String(v));
  }
  const qs = query.toString();
  return href(qs ? `${target}?${qs}` : target);
}

export function getPath(obj: any, path: string): any {
  if (!obj || !path) return undefined;
  let cur = obj;
  for (const seg of path.split(".")) {
    if (cur === null || cur === undefined) return undefined;
    cur = cur[seg];
  }
  return cur;
}

export function asList(v: unknown): any[] {
  return Array.isArray(v) ? v : [];
}

export function fmtSpecValue(value: unknown, format?: string, currency?: unknown): string {
  if (value === null || value === undefined || value === "") return t("none");
  if (format === "money") {
    const n = typeof value === "number" ? value : Number(value);
    if (!Number.isNaN(n)) return formatMoney(n, currency, app.locale);
  }
  if (format === "date") {
    const s = String(value);
    const d = /^\d{4}-\d{2}-\d{2}$/.test(s) ? new Date(s + "T00:00:00") : new Date(s);
    return Number.isNaN(d.getTime()) ? s : d.toLocaleDateString(app.locale);
  }
  if (format === "datetime") {
    const s = String(value);
    if (isDateOnly(s)) {
      const d = new Date(s + "T00:00:00");
      return Number.isNaN(d.getTime()) ? s : d.toLocaleDateString(app.locale);
    }
    return formatDateTime(s, app.locale);
  }
  if (typeof value === "number") return value.toLocaleString(app.locale);
  if (Array.isArray(value)) return value.join(", ");
  if (typeof value === "object") return JSON.stringify(value);
  return String(value);
}

function buildQuery(params: Record<string, any>, omit: string[]): string {
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (omit.includes(k) || v === undefined || v === null || v === "") continue;
    sp.set(k, String(v));
  }
  const s = sp.toString();
  return s ? "?" + s : "";
}

function enrichCurrencyTotals(res: any): any {
  if (!res || typeof res !== "object") return res;
  if (res.currencyTotals && typeof res.currencyTotals === "object") {
    const out: Record<string, any> = {};
    for (const [field, map] of Object.entries<any>(res.currencyTotals)) {
      if (map && typeof map === "object" && !Array.isArray(map) && !map.entries) {
        const entries = Object.keys(map)
          .sort()
          .map((currency) => ({ currency, amount: map[currency] }));
        out[field] = { ...map, entries };
      } else {
        out[field] = map;
      }
    }
    return { ...res, currencyTotals: out };
  }
  if (Array.isArray(res.records)) {
    const byCur: Record<string, number> = {};
    for (const rec of res.records) {
      const amt = rec?.data?.amount;
      const cur = rec?.data?.currency;
      if (typeof amt === "number" && typeof cur === "string" && cur) {
        byCur[cur] = (byCur[cur] ?? 0) + amt;
      }
    }
    const entries = Object.keys(byCur)
      .sort()
      .map((currency) => ({ currency, amount: byCur[currency] }));
    if (entries.length) {
      return { ...res, currencyTotals: { amount: { entries } } };
    }
  }
  return res;
}

const relationCache = new Map<string, Map<string, string>>();

async function enrichRelationLabels(dataset: string, collection: string, records: any[]): Promise<void> {
  if (!records.length) return;
  const res = app.resources.find((r) => r.dataset === dataset && r.collection === collection);
  if (!res) return;
  const relFields = res.fields.filter((f) => f.target);
  if (!relFields.length) return;
  await Promise.all(
    relFields.map(async (f) => {
      const target = f.target!;
      const cacheKey = `${app.tenantSeq}:${dataset}:${target}`;
      let map = relationCache.get(cacheKey);
      if (!map) {
        map = new Map<string, string>();
        try {
          const out = await api(`/resources/${encodeURIComponent(dataset)}/${encodeURIComponent(target)}/options`);
          for (const opt of out?.options ?? []) {
            if (opt?.value !== undefined) map.set(String(opt.value), String(opt.label ?? opt.value));
          }
          relationCache.set(cacheKey, map);
        } catch {}
      }
      for (const rec of records) {
        const val = rec?.data?.[f.name];
        if (val !== undefined && val !== null && val !== "" && !rec.data[f.name + "__label"]) {
          const lbl = map.get(String(val));
          if (lbl) rec.data[f.name + "__label"] = lbl;
        }
      }
    }),
  );
}

const CORE_I18N_FALLBACK: Record<string, string> = {
  "history.title": "history",
  "history.empty": "historyEmpty",
  "history.error": "historyError",
  "common.retry": "retry",
  "common.close": "close",
  "common.cancel": "cancel",
  "common.save": "save",
  "common.delete": "delete",
  "common.previous": "previous",
  "common.next": "next",
};

export async function runOperation(operation: string, params: Record<string, any>): Promise<any> {
  const ds = encodeURIComponent(String(params.dataset ?? ""));
  const col = encodeURIComponent(String(params.collection ?? ""));
  const id = encodeURIComponent(String(params.id ?? ""));

  switch (operation) {
    case "get_api_resources_dataset_collection_records": {
      const q = buildQuery(params, ["dataset", "collection"]);
      const res = await api(`/resources/${ds}/${col}/records${q}`);
      if (Array.isArray(res?.records)) {
        await enrichRelationLabels(String(params.dataset ?? ""), String(params.collection ?? ""), res.records);
      }
      return enrichCurrencyTotals(res);
    }
    case "get_api_resources_dataset_collection_records_id": {
      const res = await api(`/resources/${ds}/${col}/records/${id}`);
      if (res?.record) {
        await enrichRelationLabels(String(params.dataset ?? ""), String(params.collection ?? ""), [res.record]);
      }
      return res;
    }
    case "get_api_resources_dataset_collection_records_id_history":
      return api(`/resources/${ds}/${col}/records/${id}/history`);
    case "post_api_resources_dataset_collection_bulk": {
      const { dataset: _d, collection: _c, ...body } = params;
      return api(`/resources/${ds}/${col}/bulk`, { method: "POST", json: body });
    }
    case "post_api_resources_dataset_collection_import": {
      const fd = new FormData();
      if (params.file instanceof File) fd.append("file", params.file);
      return api(`/resources/${ds}/${col}/import`, { method: "POST", body: fd });
    }
    case "patch_api_resources_dataset_collection_records_id": {
      const { dataset: _d, collection: _c, id: _i, ...body } = params;
      return api(`/resources/${ds}/${col}/records/${id}`, { method: "PATCH", json: body });
    }
    case "delete_api_resources_dataset_collection_records_id":
      return api(`/resources/${ds}/${col}/records/${id}`, { method: "DELETE" });
    case "get_api_resources_dataset_collection_options": {
      const q = buildQuery(params, ["dataset", "collection"]);
      return api(`/resources/${ds}/${col}/options${q}`);
    }
    case "get_api_resources_dataset_collection_export_csv": {
      const q = buildQuery({ ...params, format: "csv" }, ["dataset", "collection"]);
      await download(`/resources/${ds}/${col}/export${q}`, `${params.collection ?? "export"}.csv`);
      return { ok: true };
    }
    case "get_api_resources_dataset_collection_export_xlsx": {
      const q = buildQuery({ ...params, format: "xlsx" }, ["dataset", "collection"]);
      await download(`/resources/${ds}/${col}/export${q}`, `${params.collection ?? "export"}.xlsx`);
      return { ok: true };
    }
    case "get_api_dashboards_id_widgets_widget": {
      const w = encodeURIComponent(String(params.widget ?? ""));
      return api(`/dashboards/${id}/widgets/${w}`);
    }
    default: {
      const modMatch = /^post_api_modules_([a-z0-9]+)_dataset_(.+)$/.exec(operation);
      if (modMatch) {
        const mod = encodeURIComponent(modMatch[1]);
        const action = encodeURIComponent(modMatch[2].replace(/_/g, "-"));
        const { dataset: _d, ...body } = params;
        return api(`/modules/${mod}/${ds}/${action}`, { method: "POST", json: body });
      }
      throw new Error(`Unsupported operation: ${operation}`);
    }
  }
}

export interface ScreenRuntimeConfig {
  route: string;
  dataDef: Record<string, any>;
  actionsDef: Record<string, any>;
  i18n: Record<string, Record<string, string>>;
  getRouteParams: () => Record<string, string>;
  getData: () => Record<string, any>;
  setData: (key: string, value: any) => void;
  getFilters: () => Record<string, any>;
  setFilters: (next: Record<string, any>) => void;
  getUiState: () => Record<string, any>;
  setUiState: (next: Record<string, any>) => void;
  navigate: (path: string, replace?: boolean) => void;
}

export function createScreenRuntime(cfg: ScreenRuntimeConfig) {
  function activeDataset(): string {
    const m = /^\/r\/([^/]+)/.exec(cfg.route);
    if (m) return m[1];
    return app.resources[0]?.dataset ?? "";
  }

  function context(extraScope: Record<string, any> = {}): Record<string, any> {
    const ds = activeDataset();
    const base: Record<string, any> = {
      ...cfg.getData(),
      ...extraScope,
      route: cfg.getRouteParams(),
      filters: cfg.getFilters(),
      state: cfg.getUiState(),
    };
    // Expose active dataset under module namespace keys referenced in specs (e.g. "<mod>.dataset").
    const seen = new Set<string>();
    const scan = (obj: any) => {
      if (!obj || typeof obj !== "object") return;
      if (typeof obj.$ === "string" && obj.$.endsWith(".dataset")) {
        seen.add(obj.$.slice(0, -".dataset".length));
      }
      for (const v of Object.values(obj)) scan(v);
    };
    scan(cfg.dataDef);
    scan(cfg.actionsDef);
    for (const ns of seen) {
      if (!base[ns]) base[ns] = { dataset: ds };
    }
    return base;
  }

  function resolveValue(val: any, scope: Record<string, any>): any {
    if (val && typeof val === "object" && !Array.isArray(val)) {
      if (typeof val.$ === "string") return getPath(scope, val.$);
      if (typeof val.t === "string") return tr(val.t, app.locale);
      const out: Record<string, any> = {};
      for (const [k, v] of Object.entries(val)) out[k] = resolveValue(v, scope);
      return out;
    }
    return val;
  }

  function resolveParams(params: Record<string, any> | undefined, scope: Record<string, any>): Record<string, any> {
    const out: Record<string, any> = {};
    for (const [k, v] of Object.entries(params ?? {})) {
      out[k] = resolveValue(v, scope);
    }
    return out;
  }

  function tr(key: string, locale: string): string {
    const mapped = CORE_I18N_FALLBACK[key];
    return cfg.i18n[locale]?.[key] ?? cfg.i18n.en?.[key] ?? (mapped ? t(mapped) : t(key));
  }

  async function loadSource(name: string) {
    const def = cfg.dataDef[name];
    if (!def?.operation) return;
    cfg.setData(name, { ...(cfg.getData()[name] ?? {}), loading: true, error: "" });
    try {
      const params = resolveParams(def.params, context());
      const res = await runOperation(def.operation, params);
      cfg.setData(name, { ...res, loading: false, error: "" });
    } catch (e) {
      cfg.setData(name, {
        ...(cfg.getData()[name] ?? {}),
        loading: false,
        error: e instanceof Error ? e.message : String(e),
      });
    }
  }

  function loadAll() {
    for (const name of Object.keys(cfg.dataDef)) {
      void loadSource(name);
    }
  }

  function setFilter(path: string, value: any) {
    const clean = path.startsWith("filters.") ? path.slice("filters.".length) : path;
    const parts = clean.split(".");
    const next = { ...cfg.getFilters() };
    if (parts.length === 1) {
      next[parts[0]] = value;
    } else {
      const parent = { ...(next[parts[0]] ?? {}) };
      parent[parts[1]] = value;
      next[parts[0]] = parent;
    }
    cfg.setFilters(next);
  }

  function hasPermission(perm: string, canFn: (rk: string, op: string) => boolean): boolean {
    const m = /^\/r\/([^/]+)\/([^/]+)/.exec(cfg.route);
    if (!m) return true;
    const rk = activeDataset() + "/" + m[2];
    return canFn(rk, perm);
  }

  async function runAction(name: string, extraScope: Record<string, any> = {}, extraParams?: Record<string, any>) {
    const def = cfg.actionsDef[name];
    if (!def) return;
    const scope = context(extraScope);
    const params = { ...resolveParams(def.params, scope), ...(extraParams ?? {}) };

    if (def.type === "navigate" && typeof def.route === "string") {
      let target = def.route;
      const query = new URLSearchParams();
      for (const [k, v] of Object.entries(params)) {
        if (v === undefined || v === null || v === "") continue;
        if (target.includes(":" + k)) {
          target = target.replace(":" + k, encodeURIComponent(String(v)));
        } else {
          query.set(k, String(v));
        }
      }
      // Rewrite static dataset segment to active tenant dataset when applicable.
      const ds = activeDataset();
      if (ds && /^\/r\/[^/]+\//.test(target)) {
        target = target.replace(/^\/r\/[^/]+/, "/r/" + encodeURIComponent(ds));
      }
      const qs = query.toString();
      cfg.navigate(qs ? `${target}?${qs}` : target);
      return;
    }

    if (def.type === "api" && typeof def.operation === "string") {
      if (def.confirm) {
        const msg = typeof def.confirm === "object" && def.confirm.t ? tr(def.confirm.t, app.locale) : String(def.confirm);
        if (!window.confirm(msg)) return;
      }
      try {
        await runOperation(def.operation, params);
        toast(t("saved"));
        loadAll();
      } catch (e) {
        toast(e instanceof Error ? e.message : String(e), true);
      }
      return;
    }

    if (def.type === "event") {
      switch (def.event) {
        case "reload":
          if (typeof params.source === "string") await loadSource(params.source);
          else loadAll();
          return;
        case "applySearch":
        case "applyFilters":
          loadAll();
          return;
        case "clearFilters":
          cfg.setFilters({});
          loadAll();
          return;
        case "toggleFilters": {
          const cur = cfg.getUiState();
          cfg.setUiState({ ...cur, showFilters: !cur.showFilters });
          return;
        }
        case "sort": {
          const f = String(params.field ?? "");
          if (!f) return;
          const curSort = cfg.getFilters().sort;
          setFilter("sort", curSort === f ? "-" + f : f);
          loadAll();
          return;
        }
        case "openTrash": {
          const cur = cfg.getUiState();
          cfg.setUiState({ ...cur, trash: true });
          if (cfg.dataDef.trash) await loadSource("trash");
          return;
        }
        case "closeTrash": {
          const cur = cfg.getUiState();
          cfg.setUiState({ ...cur, trash: false });
          return;
        }
        case "openFilePicker": {
          const target = String(params.target ?? "");
          if (typeof document !== "undefined" && target) {
            const el = document.getElementById("f-" + target) ?? document.querySelector<HTMLInputElement>(`input[type="file"][name="${CSS.escape(target)}"]`);
            (el as HTMLInputElement | null)?.click();
          }
          return;
        }
        case "importCsv": {
          const target = String(params.target ?? "");
          if (target && typeof document !== "undefined") {
            const el = document.getElementById("f-" + target) ?? document.querySelector<HTMLInputElement>(`input[type="file"][name="${CSS.escape(target)}"]`);
            if (el) {
              (el as HTMLInputElement).click();
              return;
            }
          }
          const cur = cfg.getUiState();
          cfg.setUiState({ ...cur, importCsv: true, importError: "" });
          return;
        }
        case "cancelImportCsv": {
          const cur = cfg.getUiState();
          cfg.setUiState({ ...cur, importCsv: false, importError: "" });
          return;
        }
        case "submitImportCsv": {
          const cur = cfg.getUiState();
          const file = cur.csvFile;
          if (!(file instanceof File)) {
            cfg.setUiState({ ...cur, importError: t("required") });
            return;
          }
          try {
            const m = /^\/r\/([^/]+)\/([^/]+)/.exec(cfg.route);
            await runOperation("post_api_resources_dataset_collection_import", {
              dataset: activeDataset(),
              collection: m?.[2] ?? "",
              file,
            });
            cfg.setUiState({ ...cur, importCsv: false, importError: "", csvFile: null });
            toast(t("saved"));
            loadAll();
          } catch (e) {
            cfg.setUiState({ ...cur, importError: e instanceof Error ? e.message : String(e) });
          }
          return;
        }
      }
    }
  }

  return { tr, context, loadSource, loadAll, setFilter, hasPermission, runAction };
}

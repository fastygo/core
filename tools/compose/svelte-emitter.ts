// Compiles core-specs v1/v2 screen specifications into Svelte 5 components.
// Domain-neutral: knows nothing about CRM, CMS or any specific module.
import { existsSync, mkdirSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { basename, dirname, join, relative, resolve } from "node:path";

type Json = Record<string, any>;

export interface PanelContractResource {
  dataset: string;
  collection: string;
  fields?: Array<{ name: string }> | null;
  actions?: Array<{ name: string; scope?: string; label?: string }>;
}

export interface PanelContractAction {
  name: string;
  scope: string;
  dataset?: string;
  collection?: string;
  endpoint?: string;
}

export interface PanelContractRoute {
  method: string;
  path: string;
  operationId: string;
  module?: string;
}

export interface PanelContract {
  version: number;
  brand?: string;
  path?: string;
  resources: PanelContractResource[];
  actions: PanelContractAction[];
  routes?: PanelContractRoute[];
  plugins?: string[];
}

export interface CompileScreenOptions {
  specPath: string;
  spec: Json;
  i18n?: Record<string, Record<string, string>>;
  runtimeImport?: string;
  inlineList?: boolean;
  repoRoot?: string;
  outDir?: string;
  contract?: PanelContract;
  customRoutes?: string[];
}

export function validateContract(contract: any): PanelContract {
  if (!contract || typeof contract !== "object" || contract.version !== 1 ||
      !Array.isArray(contract.routes) || contract.routes.length === 0) {
    throw new Error("Invalid panel contract: expected version 1 with registered API routes");
  }
  for (const key of ["resources", "actions"]) {
    if (contract[key] == null) throw new Error("Invalid panel contract: missing " + key);
    if (!Array.isArray(contract[key])) throw new Error("Invalid panel contract: " + key + " must be an array");
  }
  return contract as PanelContract;
}

export function validateSpecAgainstContract(spec: Json, contract: PanelContract, label = "spec", customRoutes: string[] = []): string[] {
  const errors: string[] = [];
  const resources = new Map(contract.resources.map((r) => [r.dataset + "/" + r.collection, r]));
  const datasets = new Set(contract.resources.map((r) => r.dataset));
  const route = typeof spec.route === "string" ? spec.route : "";
  const custom = new Set(customRoutes);
  if (spec.customRoute === true && route) custom.add(route);

  const checkRoute = (value: string, where: string) => {
    const m = /^\/r\/([^/]+)\/([^/]+)(?:\/|$)/.exec(value);
    if (!m) return;
    const [, ds, col] = m;
    if (custom.has(value)) {
      if (!datasets.has(ds)) errors.push(label + ": " + where + ' references unknown dataset "' + ds + '" not in panel contract');
      return;
    }
    if (ds === ":dataset" && col === ":collection") return;
    if (!resources.has(ds + "/" + col)) {
      errors.push(label + ": " + where + ' "' + value + '" references unknown resource "' + ds + "/" + col + '" not in panel contract');
    }
  };
  if (route) checkRoute(route, "route");

  const routeMatch = /^\/r\/([^/:]+)\/([^/:]+)(?:\/|$)/.exec(route);
  const activeDataset = routeMatch?.[1];
  const ops = new Set((contract.routes ?? []).map((r) => r.operationId));

  const checkData = (def: any, where: string) => {
    if (!def || !def.operation) {
      errors.push(label + ": " + where + " has no operation");
      return;
    }
    const op = String(def.operation);
    if (!ops.has(op)) {
      errors.push(label + ": " + where + ' references unknown operation "' + op + '" not in panel contract');
    }
    if (!/^(get|post|patch|put|delete)_api_(resources|modules)_/.test(op)) return;
    const params = def.params ?? {};
    const known = (v: any, isDataset: boolean): string | undefined => {
      if (typeof v === "string") return v;
      if (isDataset && v && typeof v === "object" && typeof v.$ === "string" && v.$.endsWith(".dataset")) return activeDataset;
      return undefined;
    };
    const ds = known(params.dataset, true);
    const col = typeof params.collection === "string" ? params.collection : undefined;
    if (ds !== undefined && !datasets.has(ds)) {
      errors.push(label + ": " + where + ' references unknown dataset "' + ds + '" not in panel contract');
      return;
    }
    if (!/^(get|post|patch|put|delete)_api_resources_/.test(op)) return;
    let matches = contract.resources.filter((r) => (ds === undefined || r.dataset === ds) && (col === undefined || r.collection === col));
    if (matches.length === 0) {
      errors.push(label + ": " + where + ' references unknown resource "' + (ds ?? "*") + "/" + (col ?? "*") + '" not in panel contract');
      return;
    }
    for (const key of Object.keys(params)) {
      if (!key.startsWith("filter.")) continue;
      const field = key.slice(7).split(".")[0];
      const withFields = matches.filter((r) => r.fields != null);
      if (withFields.length && !withFields.some((r) => r.fields!.some((f) => f.name === field)) &&
          !["id", "createdAt", "updatedAt"].includes(field)) {
        errors.push(label + ": " + where + ' filters unknown field "' + field + '" not in panel contract');
      }
    }
    const rowAction = op === "post_api_resources_dataset_collection_records_id_actions_name";
    const headerAction = op === "post_api_resources_dataset_collection_actions_name";
    if ((rowAction || headerAction) && typeof params.name === "string") {
      const found = matches.some((r) => (contract.actions ?? []).some((a) =>
        a.name === params.name && a.scope === (rowAction ? "row" : a.scope) &&
        (!a.dataset || a.dataset === r.dataset) && (!a.collection || a.collection === r.collection)));
      if (!found) errors.push(label + ": " + where + ' references unknown action "' + params.name + '" not in panel contract');
    }
    if (op === "post_api_resources_dataset_collection_bulk" && typeof params.action === "string" &&
        !["delete", "restore", "forceDelete", "update"].includes(params.action)) {
      errors.push(label + ": " + where + ' references unknown bulk action "' + params.action + '"');
    }
  };

  for (const [k, def] of Object.entries<any>(spec.data ?? {})) checkData(def, "data." + k);
  for (const [k, def] of Object.entries<any>(spec.actions ?? {})) {
    if (def?.type === "api" || def?.operation) checkData(def, "actions." + k);
    else if (def?.type === "navigate" && typeof def.route === "string") checkRoute(def.route, "actions." + k + " route");
  }
  return errors;
}

const bindingMarker = "fastygo-contract-bindings:";

function contractBindings(spec: Json): string {
  const value = JSON.stringify({
    id: spec.id, route: spec.route ?? "", customRoute: spec.customRoute === true,
    data: spec.data ?? {}, actions: spec.actions ?? {},
  });
  // Encode dashes and angle brackets so the JSON cannot terminate the HTML comment.
  return "<!-- " + bindingMarker + encodeURIComponent(value) + " -->";
}

// Optional module manifest field: a subset of the module's screen paths to load on demand.
function markLazyScreen(manifest: any, rel: string, c: CompiledScreen): CompiledScreen {
  if (manifest.lazyScreens === undefined) return c;
  if (!Array.isArray(manifest.lazyScreens)) throw new Error("lazyScreens must be an array of screen paths");
  const screens = new Set<string>(manifest.screens ?? []);
  for (const p of manifest.lazyScreens) {
    if (typeof p !== "string" || !screens.has(p)) throw new Error("lazyScreens: " + JSON.stringify(p) + " is not listed in screens");
  }
  if (manifest.lazyScreens.includes(rel)) {
    if (!c.route) throw new Error("lazyScreens: screen " + c.id + " has no route");
    c.lazy = true;
  }
  return c;
}

function moduleRegistry(compiled: CompiledScreen[]): string[] {
  return [
    "// Generated by tools/compose. Do not edit by hand.",
    'import type { SpecRoute } from "@adminity/core-web/lib/compose";',
    ...compiled.filter((c) => !c.lazy).map((c) => "import " + c.componentName + ' from "./' + c.fileName + '";'),
    ...compiled.filter((c) => c.lazy).map((c) => "const load" + c.componentName + " = () => import(" + jsStr("./" + c.fileName) + ");"),
    "",
    "export const moduleScreens: SpecRoute[] = [",
    ...compiled
      .filter((c) => c.route)
      .map((c) => "  { id: " + jsStr(c.id) + ", route: " + jsStr(c.route) + ", " +
        (c.lazy ? "load: load" + c.componentName : "component: " + c.componentName) + " },"),
    "];",
    "",
  ];
}

export interface CompiledScreen {
  id: string;
  componentName: string;
  fileName: string;
  route: string;
  code: string;
  lazy?: boolean;
}

function toPascal(id: string): string {
  return id
    .replace(/[^a-zA-Z0-9]+/g, " ")
    .trim()
    .split(/\s+/)
    .map((w) => w.charAt(0).toUpperCase() + w.slice(1))
    .join("");
}

function escHtml(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/{/g, "&#123;").replace(/}/g, "&#125;");
}

function jsStr(s: string): string {
  return JSON.stringify(s);
}

/** Compile a spec value/expression into a JS expression string. */
function compileExpr(expr: any, locals: Set<string>): string {
  if (expr === null || expr === undefined) return "undefined";
  if (typeof expr === "string" || typeof expr === "number" || typeof expr === "boolean") {
    return JSON.stringify(expr);
  }
  if (Array.isArray(expr)) {
    return "[" + expr.map((x) => compileExpr(x, locals)).join(", ") + "]";
  }
  if (typeof expr === "object") {
    if ("t" in expr && typeof expr.t === "string") {
      return `tr(${jsStr(expr.t)})`;
    }
    if ("$" in expr && typeof expr.$ === "string") {
      return compileRef(expr.$, locals);
    }
    if ("not" in expr) {
      return `!(${compileExpr(expr.not, locals)})`;
    }
    if ("exists" in expr) {
      return `((v) => v !== undefined && v !== null && v !== "")(${compileExpr(expr.exists, locals)})`;
    }
    if ("equals" in expr && Array.isArray(expr.equals) && expr.equals.length === 2) {
      return `(${compileExpr(expr.equals[0], locals)} === ${compileExpr(expr.equals[1], locals)})`;
    }
    if ("all" in expr && Array.isArray(expr.all)) {
      if (expr.all.length === 0) return "true";
      return "(" + expr.all.map((x: any) => compileExpr(x, locals)).join(" && ") + ")";
    }
    if ("any" in expr && Array.isArray(expr.any)) {
      if (expr.any.length === 0) return "false";
      return "(" + expr.any.map((x: any) => compileExpr(x, locals)).join(" || ") + ")";
    }
    if ("permission" in expr && typeof expr.permission === "string") {
      return `hasPerm(${jsStr(expr.permission)})`;
    }
    const entries = Object.entries(expr).map(([k, v]) => `${jsStr(k)}: ${compileExpr(v, locals)}`);
    return `({ ${entries.join(", ")} })`;
  }
  return "undefined";
}

function compileRef(path: string, locals: Set<string>): string {
  const parts = path.split(".");
  const head = parts[0];
  if (locals.has(head)) {
    return parts.length === 1 ? head : `getPath(${head}, ${jsStr(parts.slice(1).join("."))})`;
  }
  if (head === "route") {
    return `getPath(routeParams, ${jsStr(parts.slice(1).join("."))})`;
  }
  if (head === "filters") {
    return `getPath(filters, ${jsStr(parts.slice(1).join("."))})`;
  }
  if (head === "state") {
    return `getPath(uiState, ${jsStr(parts.slice(1).join("."))})`;
  }
  return `getPath(ctx(), ${jsStr(path)})`;
}

function compileVisible(vis: any, locals: Set<string>): string | null {
  if (vis === undefined || vis === null) return null;
  return compileExpr(vis, locals);
}

function compileAria(aria: any, locals: Set<string>): string {
  if (!aria || typeof aria !== "object") return "";
  const attrs: string[] = [];
  if (typeof aria.role === "string") attrs.push(`role=${jsStr(aria.role)}`);
  if (aria.attributes && typeof aria.attributes === "object") {
    for (const [k, v] of Object.entries(aria.attributes)) {
      if (typeof v === "boolean") {
        attrs.push(`${k}={${v ? '"true"' : '"false"'}}`);
      } else if (typeof v === "string") {
        attrs.push(`${k}=${jsStr(v)}`);
      } else if (v && typeof v === "object" && !("parts" in v)) {
        attrs.push(`${k}={${compileExpr(v, locals)}}`);
      }
    }
  }
  return attrs.length ? " " + attrs.join(" ") : "";
}

function extraClasses(node: Json): string[] {
  const cls: string[] = [];
  if (node.align === "end") cls.push("spec-align-end");
  if (node.align === "center") cls.push("spec-align-center");
  if (node.fontVariantNumeric === "tabular-nums") cls.push("spec-tabular");
  if (node.truncate) cls.push("spec-truncate");
  return cls;
}

function compileActionCall(actionName: string, extraParams: any, locals: Set<string>): string {
  const scopeObj = [...locals].length
    ? `{ ${[...locals].map((l) => `${l}`).join(", ")} }`
    : "{}";
  if (extraParams) {
    return `runAction(${jsStr(actionName)}, ${scopeObj}, ${compileExpr(extraParams, locals)})`;
  }
  return `runAction(${jsStr(actionName)}, ${scopeObj})`;
}

function collectActionFromNode(node: Json, event: string, locals: Set<string>): string | null {
  if (node.bind?.actions?.[event]) {
    const a = node.bind.actions[event];
    return compileActionCall(a.action, a.params, locals);
  }
  if (node.on?.[event]) {
    return compileActionCall(node.on[event], null, locals);
  }
  return null;
}

function compileTextValue(node: Json, locals: Set<string>): string {
  const rawExpr = node.text !== undefined ? compileExpr(node.text, locals) : node.label !== undefined ? compileExpr(node.label, locals) : '""';
  if (node.format === "money") {
    const curExpr = node.currencyField ? compileRef(node.currencyField, locals) : '""';
    return `fmtSpecValue(${rawExpr}, "money", ${curExpr})`;
  }
  if (node.format === "date" || node.format === "datetime") {
    return `fmtSpecValue(${rawExpr}, ${jsStr(node.format)})`;
  }
  return `fmtSpecValue(${rawExpr})`;
}

let widgetCounter = 0;
let currentCustomImports = new Map<string, string>();
let currentRepoRoot = "";
let currentOutDir = "";

function resolveCustomSrc(rawSrc: string): string {
  if (rawSrc.startsWith("@") || rawSrc.startsWith("./") || rawSrc.startsWith("../")) {
    return rawSrc;
  }
  if (currentRepoRoot && currentOutDir) {
    const absTarget = resolve(currentRepoRoot, rawSrc);
    let rel = relative(resolve(currentOutDir), absTarget).replace(/\\/g, "/");
    if (!rel.startsWith(".")) rel = "./" + rel;
    return rel;
  }
  return rawSrc;
}

function compileNode(node: any, locals: Set<string>, indent = "  "): string {
  if (!node || typeof node !== "object") return "";
  if (Array.isArray(node)) {
    return node.map((n) => compileNode(n, locals, indent)).filter(Boolean).join("\n");
  }

  // Control flow: when / then / else
  if ("when" in node && "then" in node) {
    const cond = compileExpr(node.when, locals);
    const thenCode = compileNode(node.then, locals, indent + "  ");
    if (node.else) {
      const elseCode = compileNode(node.else, locals, indent + "  ");
      return `${indent}{#if ${cond}}\n${thenCode}\n${indent}{:else}\n${elseCode}\n${indent}{/if}`;
    }
    return `${indent}{#if ${cond}}\n${thenCode}\n${indent}{/if}`;
  }

  // Control flow: each / as / key / do
  if ("each" in node && "as" in node && "do" in node) {
    const listExpr = `asList(${compileExpr(node.each, locals)})`;
    const itemVar = String(node.as).replace(/[^a-zA-Z0-9_]/g, "_");
    const nextLocals = new Set(locals);
    nextLocals.add(itemVar);
    const keyExpr = node.key ? compileExpr(node.key, nextLocals) : "i";
    const body = compileNode(node.do, nextLocals, indent + "  ");
    return `${indent}{#each ${listExpr} as ${itemVar}, i (${keyExpr} ?? i)}\n${body}\n${indent}{/each}`;
  }

  // Custom-component slot: { custom: "PascalName", src: "path/to/Comp.svelte", props?: {...}, visible?: ... }
  if (typeof node.custom === "string" && typeof node.src === "string") {
    const compName = String(node.custom);
    const importPath = resolveCustomSrc(String(node.src));
    currentCustomImports.set(compName, importPath);
    const propEntries = Object.entries<any>(node.props ?? {}).map(([k, v]) => `${k}={${compileExpr(v, locals)}}`);
    const attrs = propEntries.length ? " " + propEntries.join(" ") : "";
    const vis = compileVisible(node.visible, locals);
    const tag = `${vis ? indent + "  " : indent}<${compName}${attrs} />`;
    if (vis) {
      return `${indent}{#if ${vis}}\n${tag}\n${indent}{/if}`;
    }
    return tag;
  }

  if (!node.use) return "";

  if (node.use === "Dialog" || node.use === "Sheet") {
    return compileComponent(node, locals, indent);
  }
  const vis = compileVisible(node.visible, locals);
  let inner = compileComponent(node, locals, vis ? indent + "  " : indent);
  const flag = node.inlineEdit ?? node.editable;
  if (flag === true || (flag !== false && defaultInlineEdit(node))) inner = wrapInlineEdit(node, locals, inner, vis ? indent + "  " : indent);
  if (vis) {
    return `${indent}{#if ${vis}}\n${inner}\n${indent}{/if}`;
  }
  return inner;
}


let currentActions: Record<string, any> = {};

/** Href for a Link, resolved from the navigate action bound to its click. */
function linkHrefExpr(node: Json, locals: Set<string>): string {
  const bound = node.bind?.actions?.click;
  const name: string | undefined = bound?.action ?? node.on?.click;
  const def = name ? currentActions[name] : undefined;
  if (typeof node.href === "string") return jsStr(node.href);
  if (!def || def.type !== "navigate" || typeof def.route !== "string") return '"#/"';
  const params: Record<string, any> = { ...(def.params ?? {}), ...(bound?.params ?? {}) };
  const parts = Object.entries(params).map(([k, v]) => `${JSON.stringify(k)}: ${compileExpr(v, locals)}`);
  return `specHref(${jsStr(def.route)}, { ${parts.join(", ")} })`;
}


/**
 * Inline edit (inlineEdit/editable on a field node): renders the runtime InlineEdit component,
 * which uses the same PATCH endpoint and update/readonly policy as the handwritten Detail.
 * The record is taken from the node's bound path (<source>.record.data.<field> or <source>.data.<field>).
 */
/** Detail field values (a named Text bound to <source>.record.data.<name>) are inline-editable by default, like the handwritten detail. */
function defaultInlineEdit(node: Json): boolean {
  if (node.use !== "Text" || typeof node.name !== "string" || node.as === "h1") return false;
  const path = node.text?.$;
  return typeof path === "string" && path.endsWith(".record.data." + node.name);
}

function wrapInlineEdit(node: Json, locals: Set<string>, inner: string, indent: string): string {
  const path: string | undefined = node.text?.$ ?? node.bind?.value?.$ ?? node.bind?.checked?.$;
  const field = String(node.field ?? node.name ?? (path ? path.split(".").pop() : ""));
  let recordExpr = "undefined";
  let resourceExpr = "undefined";
  if (path) {
    const m = /^(.*?)\.data\.[^.]+$/.exec(path);
    if (m) {
      recordExpr = compileRef(m[1], locals);
      const src = m[1].replace(/\.record$/, "");
      resourceExpr = `${compileRef(src, locals)}?.resource`;
    }
  }
  const label = node.label ? compileExpr(node.label, locals) : JSON.stringify(field);
  const body = inner.split("\n").map((l) => "  " + l).join("\n");
  return `${indent}<InlineEdit record={${recordExpr}} resource={${resourceExpr}} field=${jsStr(field)} label={${label}} onsaved={() => rt.loadAll()}>\n${body}\n${indent}</InlineEdit>`;
}


/**
 * A breadcrumb trail (Box named "breadcrumb" or the Breadcrumb component) uses the handwritten markup:
 * <div class="crumbs"><a href=parent>Parent</a><span>/</span><span>Current</span></div>, with no navigation role.
 * A parent Button becomes a link whose href is resolved from its navigate action.
 */
function compileBreadcrumbTrail(node: Json, locals: Set<string>, indent: string): string {
  const kids: Json[] = Array.isArray(node.children) ? node.children : [];
  const parts = kids.map((child: Json, i: number) => {
    const textExpr = child.text !== undefined ? compileTextValue(child, locals) : child.label !== undefined ? compileTextValue(child, locals) : '""';
    const last = i === kids.length - 1;
    if (child.use === "Button" || child.use === "Link") {
      const hrefExpr = linkHrefExpr(child, locals);
      const onClick = collectActionFromNode(child, "click", locals);
      const clickAttr = onClick ? ` onclick={(e) => { e.preventDefault(); ${onClick}; }}` : "";
      return `${indent}  <a href={${hrefExpr}}${clickAttr}>{${textExpr}}</a>`;
    }
    if (!last && kids.length > 1 && i < kids.length - 1 && (i % 2 === 1 || kids.length === 3 && i === 1)) {
      return `${indent}  <span>{${textExpr}}</span>`;
    }
    return `${indent}  <span>{${textExpr}}</span>`;
  });
  return `${indent}<div class="crumbs">\n${parts.join("\n")}\n${indent}</div>`;
}

function compileComponent(node: Json, locals: Set<string>, indent: string): string {
  const use = String(node.use);
  const aria = compileAria(node.aria, locals);
  const extras = extraClasses(node);
  const children = () => compileNode(node.children ?? [], locals, indent + "  ");

  switch (use) {
    case "Box": {
      const tag = typeof node.as === "string" && /^[a-z][a-z0-9-]*$/.test(node.as) ? node.as : "div";
      const cls = [...extras];
      const styles: string[] = [];
      const hasCols = node.columns !== undefined;
      if (typeof node.columns === "number" && node.columns >= 1) {
        cls.push("spec-grid");
        styles.push(`--cols-base: ${node.columns}`);
      } else if (node.columns && typeof node.columns === "object") {
        cls.push("spec-grid");
        for (const bp of ["base", "sm", "md", "lg", "xl"] as const) {
          if (typeof node.columns[bp] === "number") styles.push(`--cols-${bp}: ${node.columns[bp]}`);
        }
      }
      if (node.overflowX === "auto" || node.scrollSnap) {
        cls.push("spec-kanban-board");
      } else if (node.name === "toolbar" || node.name === "actions" || node.name === "header") {
        cls.push("row");
      } else if (node.name === "filters") {
        cls.push("card", "card-body");
      } else if (!hasCols && tag === "section") {
        cls.push("spec-screen");
      } else if (!hasCols && !["table", "thead", "tbody", "tfoot", "tr", "td", "th"].includes(tag)) {
        cls.push("row");
      }
      if (typeof node.props?.gap === "number") styles.push(`gap: ${node.props.gap}px`);
      const clsAttr = cls.length ? ` class="${cls.join(" ")}"` : "";
      const styleAttr = styles.length ? ` style="${styles.join("; ")}"` : "";
      if (tag === "tr" && Array.isArray(node.children)) {
        const trBody = node.children
          .map((c: any) => {
            const s = compileNode(c, locals, indent + "  ");
            return /^\s*<(td|th)\b/.test(s) || /^\s*\{#/.test(s)
              ? s
              : `${indent}  <td>${s.trim()}</td>`;
          })
          .join("\n");
        return `${indent}<tr${clsAttr}${styleAttr}${aria}>\n${trBody}\n${indent}</tr>`;
      }
      const body = children();
      if (tag === "table" && !/^\s*<(thead|tbody|tfoot|caption|colgroup)\b/.test(body)) {
        return `${indent}<table class="data"${styleAttr}${aria}>\n${indent}  <tbody>\n${body}\n${indent}  </tbody>\n${indent}</table>`;
      }
      const boardAttr = cls.includes("spec-kanban-board") ? ` use:kanbanBoard={{ dataset: screenDataset, onmoved: () => rt.loadAll() }}` : "";
      if (node.name === "breadcrumb") return compileBreadcrumbTrail(node, locals, indent);
      return `${indent}<${tag}${clsAttr}${styleAttr}${boardAttr}${aria}>\n${body}\n${indent}</${tag}>`;
    }

    case "Card": {
      const cls = ["card", ...extras];
      const head = node.slots?.header ? compileNode(node.slots.header, locals, indent + "    ") : "";
      const body = node.slots?.body ? compileNode(node.slots.body, locals, indent + "    ") : children();
      const parts: string[] = [];
      if (head) parts.push(`${indent}  <div class="card-head">\n${head}\n${indent}  </div>`);
      if (body) parts.push(`${indent}  <div class="card-body stack">\n${body}\n${indent}  </div>`);
      return `${indent}<section class="${cls.join(" ")}"${aria}>\n${parts.join("\n")}\n${indent}</section>`;
    }

    case "DashboardWidget": {
      const id = `spec-w-${++widgetCounter}`;
      const cls = ["card", "spec-widget", ...extras];
      const body = children();
      return `${indent}<section class="${cls.join(" ")}" role="region" aria-labelledby="${id}" data-widget-variant=${jsStr(node.variant ?? "default")}${aria}>\n${indent}  <div class="card-body stack" id="${id}">\n${body}\n${indent}  </div>\n${indent}</section>`;
    }

    case "KpiTile": {
      const cls = ["card", "spec-kpi-tile", ...extras];
      const body = children();
      return `${indent}<div class="${cls.join(" ")}" role="group" data-variant=${jsStr(node.variant ?? "neutral")}${aria}>\n${body}\n${indent}</div>`;
    }

    case "KanbanColumn": {
      const cls = ["card", "spec-kanban-column", ...extras];
      const emptyExpr = node.flags?.empty ? compileExpr(node.flags.empty, locals) : null;
      const kids: any[] = Array.isArray(node.children) ? node.children : [];
      const eachIdx = kids.findIndex((c) => c && typeof c === "object" && "each" in c);
      let loadingExpr = "false";
      if (eachIdx >= 0 && typeof kids[eachIdx]?.each?.$ === "string") {
        const srcName = kids[eachIdx].each.$.split(".")[0];
        loadingExpr = `Boolean(getPath(ctx(), ${jsStr(srcName + ".loading")}))`;
      }
      const body = kids
        .map((c, idx) => {
          const rendered = compileNode(c, locals, indent + "    ");
          if (emptyExpr && eachIdx >= 0 && idx > eachIdx && (c?.use === "Text" || c?.use === "EmptyState")) {
            return `${indent}    {#if ${emptyExpr} && !(${loadingExpr})}\n${rendered}\n${indent}    {/if}`;
          }
          return rendered;
        })
        .filter(Boolean)
        .join("\n");
      const stageAttr = typeof node.name === "string" ? ` data-stage=${jsStr(node.name)}` : "";
      return `${indent}<section class="${cls.join(" ")}"${stageAttr}${aria}>\n${indent}  <div class="card-body stack" style="gap: 8px">\n${body}\n${indent}  </div>\n${indent}</section>`;
    }

    case "KanbanCard": {
      const cls = ["card", "spec-kanban-card", ...extras];
      const body = children();
      const item = [...locals].find((l) => l !== "i");
      const idAttr = item ? ` data-record-id={${item}.id}` : "";
      return `${indent}<article class="${cls.join(" ")}" role="group" tabindex="0" draggable="true"${idAttr}${aria}>\n${body}\n${indent}</article>`;
    }

    case "Timeline": {
      const cls = ["spec-timeline", ...extras];
      const body = children();
      return `${indent}<div class="${cls.join(" ")}"${aria}>\n${body}\n${indent}</div>`;
    }

    case "Form": {
      const onSubmit = collectActionFromNode(node, "submit", locals);
      const submitAttr = onSubmit ? ` onsubmit={(e) => { e.preventDefault(); ${onSubmit}; }}` : "";
      const body = children();
      return `${indent}<form class="row" style="gap: 12px; align-items: flex-end; flex-wrap: wrap"${submitAttr}${aria}>\n${body}\n${indent}</form>`;
    }

    case "FormField": {
      const lbl = node.slots?.label ? compileNode(node.slots.label, locals, indent + "  ") : "";
      const ctrl = node.slots?.control ? compileNode(node.slots.control, locals, indent + "  ") : children();
      return `${indent}<div class="field"${aria}>\n${lbl}\n${ctrl}\n${indent}</div>`;
    }

    case "Label": {
      const val = compileTextValue(node, locals);
      const forAttr = node.name ? ` for=${jsStr("f-" + node.name)}` : "";
      return `${indent}<label class="spec-label"${forAttr}${aria}>{${val}}</label>`;
    }

    case "Input": {
      const idAttr = node.name ? ` id=${jsStr("f-" + node.name)}` : "";
      const rawType = typeof node.type === "string" ? node.type : typeof node.props?.type === "string" ? node.props.type : node.name === "csvFile" ? "file" : "text";
      const rawAccept = typeof node.accept === "string" ? node.accept : typeof node.props?.accept === "string" ? node.props.accept : node.name === "csvFile" ? ".csv,text/csv" : "";
      const acceptAttr = rawAccept ? ` accept=${jsStr(rawAccept)}` : "";
      if (rawType === "file") {
        const stateKey = node.name || "file";
        const hidden = node.visuallyHidden === true ? ` class="sr-only" tabindex="-1"` : "";
        const onChange = collectActionFromNode(node, "change", locals);
        const after = onChange ? ` ${onChange};` : "";
        return `${indent}<input type="file"${idAttr} name=${jsStr(stateKey)}${acceptAttr}${hidden} onchange={(e) => { uiState = { ...uiState, [${jsStr(stateKey)}]: (e.currentTarget as HTMLInputElement).files?.[0] ?? null };${after} }}${aria} />`;
      }
      const ph = node.label ? ` placeholder={${compileExpr(node.label, locals)}}` : "";
      const valPath = node.bind?.value?.$;
      const valAttr = valPath ? ` value={getFilter(${jsStr(valPath)})}` : "";
      const onChange = collectActionFromNode(node, "change", locals);
      const onSubmit = collectActionFromNode(node, "submit", locals);
      const inputHandler = valPath
        ? ` oninput={(e) => setFilter(${jsStr(valPath)}, e.currentTarget.value)}`
        : "";
      const changeHandler = onChange ? ` onchange={() => { ${onChange}; }}` : "";
      const keyHandler = onSubmit ? ` onkeydown={(e) => { if (e.key === "Enter") { e.preventDefault(); ${onSubmit}; } }}` : "";
      const hidden = node.visuallyHidden === true ? ` class="sr-only"` : "";
      return `${indent}<input type=${jsStr(rawType)}${idAttr}${acceptAttr}${hidden}${ph}${valAttr}${inputHandler}${changeHandler}${keyHandler}${aria} />`;
    }

    case "DateInput": {
      const idAttr = node.name ? ` id=${jsStr("f-" + node.name)}` : "";
      const valPath = node.bind?.value?.$;
      const valAttr = valPath ? ` value={getFilter(${jsStr(valPath)})}` : "";
      const onChange = collectActionFromNode(node, "change", locals);
      const changeHandler = valPath
        ? ` onchange={(e) => { setFilter(${jsStr(valPath)}, e.currentTarget.value); ${onChange ? onChange + ";" : ""} }}`
        : onChange
          ? ` onchange={() => { ${onChange}; }}`
          : "";
      return `${indent}<input type="date"${idAttr}${valAttr}${changeHandler}${aria} />`;
    }

    case "Select": {
      const idAttr = node.name ? ` id=${jsStr("f-" + node.name)}` : "";
      const valPath = node.bind?.value?.$;
      const valAttr = valPath ? ` value={getFilter(${jsStr(valPath)})}` : "";
      const onChange = collectActionFromNode(node, "change", locals);
      const changeHandler = valPath
        ? ` onchange={(e) => { setFilter(${jsStr(valPath)}, e.currentTarget.value); ${onChange ? onChange + ";" : ""} }}`
        : onChange
          ? ` onchange={() => { ${onChange}; }}`
          : "";
      const optSrc = node.bind?.options;
      const optExpr = optSrc ? `asList(getPath(ctx(), ${jsStr(optSrc.source + "." + (optSrc.field ?? "options"))}))` : "[]";
      return `${indent}<select${idAttr}${valAttr}${changeHandler}${aria}>\n${indent}  <option value="">{t("all")}</option>\n${indent}  {#each ${optExpr} as opt}<option value={opt.id ?? opt.value ?? opt}>{opt.label ?? opt.id ?? opt}</option>{/each}\n${indent}</select>`;
    }

    case "Switch": {
      // Booleans render like the handwritten Cell: a switch button reflecting the actual value.
      const chkPath = node.bind?.checked?.$ ?? node.bind?.value?.$;
      const chkExpr = chkPath ? compileRef(chkPath, locals) : "false";
      const on = `Boolean(${chkExpr})`;
      const disabled = node.disabled === false ? "" : " disabled";
      const rest = compileAria(
        node.aria
          ? { ...node.aria, role: undefined, attributes: Object.fromEntries(Object.entries(node.aria.attributes ?? {}).filter(([k]) => k !== "aria-checked")) }
          : undefined,
        locals,
      );
      return `${indent}<button type="button" role="switch" aria-checked={${on} ? "true" : "false"}${disabled}${rest}></button>`;
    }

    case "Breadcrumb": {
      return compileBreadcrumbTrail(node, locals, indent);
    }

    case "Checkbox": {
      const chkPath = node.bind?.checked?.$;
      const chkExpr = chkPath ? compileRef(chkPath, locals) : "false";
      const onChange = collectActionFromNode(node, "change", locals);
      const changeHandler = onChange ? ` onchange={() => { ${onChange}; }}` : "";
      const lbl = node.label ? ` <span>{${compileExpr(node.label, locals)}}</span>` : "";
      return `${indent}<label class="row" style="gap: 6px"><input type="checkbox" checked={Boolean(${chkExpr})}${changeHandler}${aria} />${lbl}</label>`;
    }

    case "Button": {
      const cls = [...extras];
      if (node.variant === "primary") cls.push("primary");
      if (node.variant === "danger" || node.variant === "destructive") cls.push("danger");
      if (node.variant === "ghost") cls.push("ghost");
      if (node.size === "sm") cls.push("sm");
      const clsAttr = cls.length ? ` class="${cls.join(" ")}"` : "";
      const onClick = collectActionFromNode(node, "click", locals);
      const clickAttr = onClick ? ` onclick={() => { ${onClick}; }}` : "";
      const iconHtml = node.icon ? `<Icon name=${jsStr(node.icon)} small />` : "";
      const textExpr = node.text !== undefined ? compileTextValue(node, locals) : node.label !== undefined ? compileTextValue(node, locals) : "";
      const inner = textExpr ? `${iconHtml}{${textExpr}}` : iconHtml;
      return `${indent}<button type="button"${clsAttr}${clickAttr}${aria}>${inner}</button>`;
    }

    case "Link": {
      const cls = [...extras];
      const clsAttr = cls.length ? ` class="${cls.join(" ")}"` : "";
      const onClick = collectActionFromNode(node, "click", locals);
      const clickAttr = onClick ? ` onclick={(e) => { e.preventDefault(); ${onClick}; }}` : "";
      const textExpr = compileTextValue(node, locals);
      const hrefExpr = linkHrefExpr(node, locals);
      return `${indent}<a href={${hrefExpr}}${clsAttr}${clickAttr}${aria}>{${textExpr}}</a>`;
    }

    case "Badge": {
      const cls = ["badge", ...extras];
      if (node.variant === "danger" || node.variant === "destructive") cls.push("danger");
      if (node.variant === "positive" || node.variant === "success") cls.push("positive");
      const textExpr = compileTextValue(node, locals);
      return `${indent}<span class="${cls.join(" ")}"${aria}>{localizeValue(app.locale, ${textExpr})}</span>`;
    }

    case "Text": {
      const tag = typeof node.as === "string" && /^[a-z][a-z0-9-]*$/.test(node.as) ? node.as : "span";
      const cls = [...extras];
      if (node.format === "money") cls.push("money");
      const clsAttr = cls.length ? ` class="${cls.join(" ")}"` : "";
      const textExpr = compileTextValue(node, locals);
      return `${indent}<${tag}${clsAttr}${aria}>{${textExpr}}</${tag}>`;
    }

    case "Skeleton": {
      const v = typeof node.variant === "string" ? node.variant : "line";
      return `${indent}<div class="skeleton skeleton-${v}" aria-hidden="true"${aria}></div>`;
    }

    case "EmptyState": {
      const iconHtml = node.icon ? `<Icon name=${jsStr(node.icon)} />` : "";
      const textExpr = node.text !== undefined || node.label !== undefined ? `<span>{${compileTextValue(node, locals)}}</span>` : "";
      const body = children();
      return `${indent}<div class="empty"${aria}>${iconHtml}${textExpr}${body}</div>`;
    }

    case "Table": {
      const headNodes = node.slots?.header ?? [];
      const bodyNodes = node.slots?.body ?? [];
      const headArr = Array.isArray(headNodes) ? headNodes : [headNodes];
      let headHtml: string;
      if (headArr.some((n: any) => n && (n.as === "thead" || n.as === "tr"))) {
        headHtml = compileNode(headNodes, locals, indent + "    ");
      } else {
        const headCells = headArr
          .map((c: any) => `${indent}        <th${c.align === "end" ? ' class="num"' : ""}>${compileNode(c, locals, "").trim()}</th>`)
          .join("\n");
        headHtml = `${indent}    <thead><tr>\n${headCells}\n${indent}    </tr></thead>`;
      }
      const bodyArr = Array.isArray(bodyNodes) ? bodyNodes : [bodyNodes];
      let bodySection: string;
      if (bodyArr.some((n: any) => n && n.as === "tbody")) {
        bodySection = compileNode(bodyNodes, locals, indent + "    ");
      } else {
        const rowSrc = node.bind?.rows;
        let bodyHtml: string;
        if (rowSrc && !Array.isArray(bodyNodes) && bodyNodes && "each" in bodyNodes) {
          bodyHtml = compileNode(bodyNodes, locals, indent + "      ");
        } else if (Array.isArray(bodyNodes) && bodyNodes.some((n: any) => n && "each" in n)) {
          bodyHtml = compileNode(bodyNodes, locals, indent + "      ");
        } else if (rowSrc) {
          const nextLocals = new Set(locals);
          nextLocals.add("row");
          const cells = (Array.isArray(bodyNodes) ? bodyNodes : [bodyNodes])
            .map((c: any) => `${indent}          <td${c.align === "end" ? ' class="num"' : ""}>${compileNode(c, nextLocals, "").trim()}</td>`)
            .join("\n");
          bodyHtml = `${indent}      {#each asList(getPath(ctx(), ${jsStr(rowSrc.source + "." + (rowSrc.field ?? "records"))})) as row, i (row.id ?? i)}\n${indent}        <tr>\n${cells}\n${indent}        </tr>\n${indent}      {/each}`;
        } else {
          bodyHtml = compileNode(bodyNodes, locals, indent + "      ");
        }
        bodySection = `${indent}    <tbody>\n${bodyHtml}\n${indent}    </tbody>`;
      }
      return `${indent}<div class="table-wrap"${aria}>\n${indent}  <table class="data">\n${headHtml}\n${bodySection}\n${indent}  </table>\n${indent}</div>`;
    }

    case "RelatedRecords": {
      const bind = node.bind?.items;
      const src = bind?.source || "record";
      const field = bind?.field || "related";
      return `${indent}<RelatedRecords related={asList(getPath(ctx(), ${jsStr(src + "." + field)}))} />`;
    }
    case "History": {
      const bindEnt = node.bind?.entries;
      const src = bindEnt?.source ?? "history";
      const field = bindEnt?.field ?? "history";
      const labelObj = node.aria?.attributes?.["aria-label"];
      const titleProp = labelObj ? ` title={${compileExpr(labelObj, locals)}}` : "";
      return `${indent}<History entries={asList(getPath(ctx(), ${jsStr(src + "." + field)}))} state={getPath(ctx(), ${jsStr(src + ".loading")}) ? "loading" : getPath(ctx(), ${jsStr(src + ".error")}) ? "error" : "ready"}${titleProp} onretry={() => rt.loadSource(${jsStr(src)})} />`;
    }

    case "Chart": {
      const labelObj = node.aria?.attributes?.["aria-label"];
      const labelExpr = labelObj ? compileExpr(labelObj, locals) : '""';
      const plotBox = (node.children ?? []).find((c: any) => c?.name === "plot");
      const eachNode = (plotBox?.children ?? []).find((c: any) => c && "each" in c);
      const listExpr = eachNode ? `asList(${compileExpr(eachNode.each, locals)})` : "[]";
      const rowKids: any[] = eachNode?.do?.children ?? [];
      const valNode = rowKids[1] ?? rowKids[0];
      const lblNode = rowKids[0];
      const valPath = typeof valNode?.text?.$ === "string" ? valNode.text.$.replace(/^[^.]+\./, "") : "value";
      const lblPath = typeof lblNode?.text?.$ === "string" ? lblNode.text.$.replace(/^[^.]+\./, "") : "key";
      const valFmt = valNode?.format ? jsStr(valNode.format) : "undefined";
      const curPath = typeof valNode?.currencyField === "string" ? valNode.currencyField.replace(/^[^.]+\./, "") : "";
      const valTextExpr = curPath
        ? `fmtSpecValue(getPath(b, ${jsStr(valPath)}), ${valFmt}, getPath(b, ${jsStr(curPath)}))`
        : `fmtSpecValue(getPath(b, ${jsStr(valPath)}), ${valFmt})`;
      const lblFmt = lblNode?.format ? jsStr(lblNode.format) : "undefined";
      const lblTextExpr = `fmtSpecValue(getPath(b, ${jsStr(lblPath)}), ${lblFmt})`;
      return [
        `${indent}<figure class="spec-chart" role="figure" aria-label={${labelExpr}} style="margin: 0">`,
        `${indent}  <div class="chart-plot">`,
        `${indent}    <svg viewBox="0 0 480 240" role="img" aria-label={${labelExpr}}>`,
        `${indent}      <line x1="32" x2="464" y1="208" y2="208" stroke="var(--border)" />`,
        `${indent}      {#each ${listExpr} as b, i}`,
        `${indent}        <rect x={32 + i * (432 / Math.max(1, ${listExpr}.length)) + ((432 / Math.max(1, ${listExpr}.length)) - Math.max(12, Math.min(48, 380 / Math.max(1, ${listExpr}.length) - 8))) / 2} y={208 - (Math.abs(Number(getPath(b, ${jsStr(valPath)}) ?? 0)) * 176) / Math.max(1, ...${listExpr}.map((x: any) => Math.abs(Number(getPath(x, ${jsStr(valPath)}) ?? 0))))} width={Math.max(12, Math.min(48, 380 / Math.max(1, ${listExpr}.length) - 8))} height={Math.max(2, (Math.abs(Number(getPath(b, ${jsStr(valPath)}) ?? 0)) * 176) / Math.max(1, ...${listExpr}.map((x: any) => Math.abs(Number(getPath(x, ${jsStr(valPath)}) ?? 0)))))} rx="4" fill={"var(--chart-" + ((i % 5) + 1) + ")"} />`,
        `${indent}      {/each}`,
        `${indent}    </svg>`,
        `${indent}  </div>`,
        `${indent}  <div class="chart-legend">`,
        `${indent}    {#each ${listExpr} as b, i}`,
        `${indent}      <span class="legend-item"><span class={"swatch swatch-" + ((i % 5) + 1)} aria-hidden="true"></span><span>{${lblTextExpr}}: {${valTextExpr}}</span></span>`,
        `${indent}    {/each}`,
        `${indent}  </div>`,
        `${indent}</figure>`,
      ].join("\n");
    }

    case "Dialog":
    case "Sheet": {
      const openExpr = node.visible ? compileVisible(node.visible, locals) : "false";
      const labelObj = node.aria?.attributes?.["aria-label"];
      const labelExpr = labelObj ? compileExpr(labelObj, locals) : '""';
      const stateKey = typeof node.visible?.$ === "string" && node.visible.$.startsWith("state.")
        ? node.visible.$.slice("state.".length)
        : node.name ?? "open";
      const isSheet = use === "Sheet" ? " sheet" : "";
      const body = children();
      return `${indent}<Dialog open={Boolean(${openExpr})} label={${labelExpr}}${isSheet} onclose={() => { uiState = { ...uiState, [${jsStr(stateKey)}]: false }; }}>\n${body}\n${indent}</Dialog>`;
    }

    case "Pagination": {
      const nextSrc = node.bind?.nextCursor;
      const nextExpr = nextSrc ? `Boolean(getPath(ctx(), ${jsStr(nextSrc.source + "." + (nextSrc.field ?? "nextCursor"))}))` : "false";
      const nextVal = nextSrc ? `getPath(ctx(), ${jsStr(nextSrc.source + "." + (nextSrc.field ?? "nextCursor"))})` : '""';
      const pagePath = node.bind?.page?.$ ?? "filters.page";
      const cursorPath = node.bind?.cursor?.$ ?? "filters.cursor";
      return [
        `${indent}<div class="pager row" style="justify-content: flex-end; gap: 8px"${aria}>`,
        `${indent}  <button type="button" class="sm" disabled={(Number(getFilter(${jsStr(pagePath)})) || 1) <= 1} onclick={() => { const p = Math.max(1, (Number(getFilter(${jsStr(pagePath)})) || 1) - 1); setFilter(${jsStr(pagePath)}, p); setFilter(${jsStr(cursorPath)}, ""); rt.loadAll(); }}>{t("previous")}</button>`,
        `${indent}  <span class="muted">{Number(getFilter(${jsStr(pagePath)})) || 1}</span>`,
        `${indent}  <button type="button" class="sm" disabled={!(${nextExpr})} onclick={() => { const p = (Number(getFilter(${jsStr(pagePath)})) || 1) + 1; setFilter(${jsStr(pagePath)}, p); setFilter(${jsStr(cursorPath)}, ${nextVal} ?? ""); rt.loadAll(); }}>{t("next")}</button>`,
        `${indent}</div>`,
      ].join("\n");
    }

    default: {
      const body = children();
      return `${indent}<div class="${["spec-node", ...extras].join(" ")}" data-use=${jsStr(use)}${aria}>\n${body}\n${indent}</div>`;
    }
  }
}

export function compileScreen(opts: CompileScreenOptions): CompiledScreen {
  const compiled = compileScreenCode(opts);
  if (opts.contract) {
    const marker = contractBindings({ ...opts.spec, id: compiled.id });
    const i = compiled.code.indexOf("<script");
    compiled.code = compiled.code.slice(0, i) + marker + "\n" + compiled.code.slice(i);
  }
  return compiled;
}

function compileScreenCode(opts: CompileScreenOptions): CompiledScreen {
  widgetCounter = 0;
  currentCustomImports = new Map<string, string>();
  currentRepoRoot = opts.repoRoot ?? "";
  currentOutDir = opts.outDir ?? "";
  if (opts.contract) {
    validateContract(opts.contract);
    const errs = validateSpecAgainstContract(opts.spec, opts.contract, basename(opts.specPath), opts.customRoutes);
    if (errs.length) throw new Error(errs.join("\n"));
  }
  const { spec, i18n = {}, runtimeImport = "@adminity/core-web/lib/compose", inlineList = false } = opts;
  const id = String(spec.id ?? basename(opts.specPath, ".json"));
  const componentName = toPascal(id) + "Screen";
  const fileName = componentName + ".svelte";
  const route = String(spec.route ?? "");

  const dataDef = spec.data ?? {};
  const actionsDef = spec.actions ?? {};
  currentActions = actionsDef;

  // Resource list screens (/r/:dataset/:collection) compose the real List component so
  // relation display resolution, selection, pager, breadcrumbs, tabs, saved views, column
  // picker, sorting, inline edit, CSV import dialog and Trash sheet stay at 100% parity.
  const listRouteMatch = /^\/r\/([^/:]+)\/([^/:]+)$/.exec(route);
  const hasRecordsOp = Object.values(dataDef).some(
    (d: any) => d?.operation === "get_api_resources_dataset_collection_records",
  );
  const viewJson = JSON.stringify(spec.view ?? {});
  const isResourceList = !inlineList && Boolean(listRouteMatch) && hasRecordsOp && viewJson.includes('"use":"Table"') && !viewJson.includes('"use":"KanbanColumn"');
  if (isResourceList && listRouteMatch) {
    const [, dataset, collection] = listRouteMatch;
    const code = `<!-- Generated by tools/compose from ${basename(opts.specPath)}. Do not edit by hand. -->
<script lang="ts">
  import List from "@adminity/core-web/components/List.svelte";

  let { routeParams = {} }: { routeParams?: Record<string, string> } = $props();
  const dataset = $derived(routeParams.dataset || ${jsStr(dataset)});
  const collection = $derived(routeParams.collection || ${jsStr(collection)});
</script>

<List {dataset} {collection} />
`;
    return { id, route, componentName, fileName, code };
  }

  const viewHtml = compileNode(spec.view, new Set<string>(), "  ");
  const extraImports: string[] = [];
  if (viewHtml.includes("<History ")) extraImports.push('  import History from "@adminity/core-web/components/History.svelte";');
  if (viewHtml.includes("<RelatedRecords ")) extraImports.push('  import RelatedRecords from "@adminity/core-web/components/RelatedRecords.svelte";');
  if (viewHtml.includes("use:kanbanBoard")) extraImports.push('  import { kanbanBoard } from "@adminity/core-web/lib/kanban";');
  if (viewHtml.includes("<InlineEdit")) extraImports.push('  import InlineEdit from "@adminity/core-web/components/InlineEdit.svelte";');
  if (viewHtml.includes("<Dialog ")) extraImports.push('  import Dialog from "@adminity/core-web/components/Dialog.svelte";');
  for (const [compName, importPath] of currentCustomImports) {
    extraImports.push(`  import ${compName} from ${jsStr(importPath)};`);
  }

  const code = `<!-- Generated by tools/compose from ${basename(opts.specPath)}. Do not edit by hand. -->
<script lang="ts">
  import { untrack } from "svelte";
  import Icon from "@adminity/core-web/lib/Icon.svelte";${extraImports.length ? "\n" + extraImports.join("\n") : ""}
  import { app, t, can } from "@adminity/core-web/lib/state.svelte";
  import { localizeValue } from "@adminity/core-web/lib/i18n";
  import { navigate } from "@adminity/core-web/lib/router.svelte";
  import {
    asList,
    createScreenRuntime,
    fmtSpecValue,
    getPath,
    specHref,
  } from ${jsStr(runtimeImport)};

  let { routeParams = {} }: { routeParams?: Record<string, string> } = $props();

  const screenData = ${JSON.stringify(dataDef, null, 2)};
  const screenActions = ${JSON.stringify(actionsDef, null, 2)};
  const screenI18n: Record<string, Record<string, string>> = ${JSON.stringify(i18n, null, 2)};
  const screenRoute = ${jsStr(route)};
  const screenDataset = ${jsStr(/^\/r\/([^/:]+)/.exec(route)?.[1] ?? "")};

  let data = $state<Record<string, any>>({});
  let filters = $state<Record<string, any>>({});
  let uiState = $state<Record<string, any>>({ showFilters: false });

  const rt = createScreenRuntime({
    route: screenRoute,
    dataDef: screenData,
    actionsDef: screenActions,
    i18n: screenI18n,
    getRouteParams: () => routeParams,
    getData: () => data,
    setData: (k, v) => { data = { ...data, [k]: v }; },
    getFilters: () => filters,
    setFilters: (next) => { filters = next; },
    getUiState: () => uiState,
    setUiState: (next) => { uiState = next; },
    navigate,
  });

  const tr = (key: string) => rt.tr(key, app.locale);
  const ctx = () => rt.context();
  const getFilter = (path: string) => getPath({ filters }, path) ?? "";
  const setFilter = (path: string, value: any) => rt.setFilter(path, value);
  const hasPerm = (perm: string) => rt.hasPermission(perm, can);
  const runAction = (name: string, scope: Record<string, any> = {}, extra?: Record<string, any>) =>
    rt.runAction(name, scope, extra);

  $effect(() => {
    void routeParams;
    void app.tenantSeq;
    untrack(() => rt.loadAll());
  });
</script>

${viewHtml}
`;

  return { id, componentName, fileName, route, code };
}

export function compileManifestScreens(manifestPath: string, outDir: string, checkOnly = false, contractPath?: string): { files: string[]; diffs: string[] } {
  const absManifest = resolve(manifestPath);
  const repoRoot = resolve(dirname(absManifest), "../../..");
  const manifest = JSON.parse(readFileSync(absManifest, "utf8"));
  const i18n: Record<string, Record<string, string>> = {};
  for (const [locale, rel] of Object.entries<string>(manifest.i18n ?? {})) {
    if (locale !== "en" && locale !== "ru") throw new Error("Unsupported manifest locale: " + locale);
    const p = resolve(repoRoot, rel);
    if (existsSync(p)) i18n[locale] = JSON.parse(readFileSync(p, "utf8"));
  }

  const contract: PanelContract | undefined = contractPath !== undefined
    ? validateContract(JSON.parse(readFileSync(resolve(contractPath), "utf8")))
    : undefined;
  const specs = ((manifest.screens ?? []) as string[]).map((rel) => {
    const specPath = resolve(repoRoot, rel);
    return { specPath, spec: JSON.parse(readFileSync(specPath, "utf8")) as Json };
  });
  const customRoutes = specs.filter((x) => x.spec.customRoute === true && x.spec.route).map((x) => String(x.spec.route));
  if (contract) {
    const errors = specs.flatMap((x) => validateSpecAgainstContract(x.spec, contract, basename(x.specPath), customRoutes));
    const seen = new Set<string>();
    for (const x of specs) {
      const id = String(x.spec.id ?? basename(x.specPath, ".json"));
      if (seen.has(toPascal(id))) errors.push(basename(x.specPath) + ": duplicate screen " + id);
      seen.add(toPascal(id));
    }
    if (errors.length) throw new Error(errors.join("\n"));
  }
  const compiled: CompiledScreen[] = [];
  for (const [i, { specPath, spec }] of specs.entries()) {
    compiled.push(markLazyScreen(manifest, manifest.screens[i], compileScreen({ specPath, spec, i18n, repoRoot, outDir, contract, customRoutes })));
  }

  const regLines = moduleRegistry(compiled);
  const expected = new Map<string, string>();
  for (const c of compiled) expected.set(c.fileName, c.code);
  expected.set("registry.ts", regLines.join("\n"));

  const diffs: string[] = [];
  if (!checkOnly) mkdirSync(outDir, { recursive: true });
  for (const [name, content] of expected) {
    const target = join(outDir, name);
    if (checkOnly) {
      if (!existsSync(target) || readFileSync(target, "utf8") !== content) {
        diffs.push(name);
      }
    } else {
      writeFileSync(target, content);
    }
  }
  if (contract && diffs.length === 0) {
    const errors = validateGeneratedScreens(outDir, compiled.map((c) => c.fileName), contract, customRoutes);
    for (const [name, content] of expected) {
      const target = join(outDir, name);
      if (!existsSync(target) || readFileSync(target, "utf8") !== content) {
        errors.push(name + ": generated file differs from the compiled specification");
      }
    }
    if (errors.length) throw new Error(errors.join("\n"));
  }
  return { files: [...expected.keys()].sort(), diffs };
}

// Compiles screens from zero, one, or multiple module manifests into a single
// composed registry.ts, rejecting cross-module collisions of module names,
// screen IDs, routes, workflow actions, and entity datasets.
export function compileManifestsScreens(
  manifestPaths: string[],
  outDir: string,
  checkOnly = false,
  contractPath?: string,
): { files: string[]; diffs: string[] } {
  if (manifestPaths.length === 1) {
    return compileManifestScreens(manifestPaths[0], outDir, checkOnly, contractPath);
  }
  const contract: PanelContract | undefined = contractPath !== undefined
    ? validateContract(JSON.parse(readFileSync(resolve(contractPath), "utf8")))
    : undefined;

  const modNames = new Map<string, string>();
  const screenIds = new Map<string, string>();
  const routes = new Map<string, string>();
  const actions = new Map<string, string>();
  const datasets = new Map<string, string>();
  const errors: string[] = [];

  type LoadedSpec = {
    modName: string;
    repoRoot: string;
    specPath: string;
    spec: Json;
    i18n: Record<string, Record<string, string>>;
    rel: string;
    manifest: Json;
  };
  const loaded: LoadedSpec[] = [];

  for (const mp of manifestPaths) {
    const absManifest = resolve(mp);
    const repoRoot = resolve(dirname(absManifest), "../../..");
    const manifest = JSON.parse(readFileSync(absManifest, "utf8"));
    const modName = String(manifest.name ?? basename(dirname(absManifest))).trim();
    if (!modName) {
      errors.push(absManifest + ": manifest name is required");
      continue;
    }
    if (modNames.has(modName)) {
      errors.push(`module collision: duplicate manifest name "${modName}" (${modNames.get(modName)} and ${absManifest})`);
    } else {
      modNames.set(modName, absManifest);
    }

    for (const ent of (manifest.entities ?? []) as Array<{ dataset?: string }>) {
      const ds = String(ent.dataset ?? "").trim();
      if (!ds) continue;
      if (datasets.has(ds)) {
        errors.push(`dataset collision: "${ds}" declared by both module "${datasets.get(ds)}" and module "${modName}"`);
      } else {
        datasets.set(ds, modName);
      }
    }

    for (const wf of (manifest.workflows ?? []) as Array<{ name?: string; action?: string }>) {
      const act = String(wf.action ?? wf.name ?? "").trim();
      if (!act) continue;
      if (actions.has(act)) {
        errors.push(`action collision: "${act}" declared by both module "${actions.get(act)}" and module "${modName}"`);
      } else {
        actions.set(act, modName);
      }
    }

    const i18n: Record<string, Record<string, string>> = {};
    for (const [locale, rel] of Object.entries<string>(manifest.i18n ?? {})) {
      if (locale !== "en" && locale !== "ru") throw new Error("Unsupported manifest locale: " + locale);
      const p = resolve(repoRoot, rel);
      if (existsSync(p)) i18n[locale] = JSON.parse(readFileSync(p, "utf8"));
    }

    for (const rel of (manifest.screens ?? []) as string[]) {
      const specPath = resolve(repoRoot, rel);
      const spec = JSON.parse(readFileSync(specPath, "utf8")) as Json;
      const id = String(spec.id ?? basename(specPath, ".json"));
      const pascal = toPascal(id);
      if (screenIds.has(pascal)) {
        errors.push(`screen collision: "${id}" declared by both module "${screenIds.get(pascal)}" and module "${modName}"`);
      } else {
        screenIds.set(pascal, modName);
      }
      if (spec.route) {
        const rt = String(spec.route).trim();
        if (routes.has(rt)) {
          errors.push(`route collision: "${rt}" declared by both module "${routes.get(rt)}" and module "${modName}"`);
        } else {
          routes.set(rt, modName);
        }
      }
      loaded.push({ modName, repoRoot, specPath, spec, i18n, rel, manifest });
    }
  }

  const customRoutes = loaded.filter((x) => x.spec.customRoute === true && x.spec.route).map((x) => String(x.spec.route));
  if (contract) {
    for (const x of loaded) {
      errors.push(...validateSpecAgainstContract(x.spec, contract, x.modName + "/" + basename(x.specPath), customRoutes));
    }
  }
  if (errors.length) throw new Error(errors.join("\n"));

  const compiled: CompiledScreen[] = [];
  for (const x of loaded) {
    compiled.push(markLazyScreen(x.manifest, x.rel, compileScreen({ specPath: x.specPath, spec: x.spec, i18n: x.i18n, repoRoot: x.repoRoot, outDir, contract, customRoutes })));
  }

  const regLines = moduleRegistry(compiled);
  const expected = new Map<string, string>();
  for (const c of compiled) expected.set(c.fileName, c.code);
  expected.set("registry.ts", regLines.join("\n"));

  const diffs: string[] = [];
  if (!checkOnly) mkdirSync(outDir, { recursive: true });
  for (const [name, content] of expected) {
    const target = join(outDir, name);
    if (checkOnly) {
      if (!existsSync(target) || readFileSync(target, "utf8") !== content) {
        diffs.push(name);
      }
    } else {
      writeFileSync(target, content);
    }
  }
  if (contract && diffs.length === 0 && compiled.length > 0) {
    const vErrors = validateGeneratedScreens(outDir, compiled.map((c) => c.fileName), contract, customRoutes);
    if (vErrors.length) throw new Error(vErrors.join("\n"));
  }
  return { files: [...expected.keys()].sort(), diffs };
}


function readJSONObject(code: string, variable: string): any {
  const marker = "const " + variable + " = ";
  const start = code.indexOf(marker);
  if (start < 0) throw new Error("missing " + variable);
  let i = start + marker.length;
  const begin = i;
  let depth = 0, quoted = false, escaped = false;
  for (; i < code.length; i++) {
    const c = code[i];
    if (quoted) {
      if (escaped) escaped = false;
      else if (c === "\\") escaped = true;
      else if (c === '"') quoted = false;
    } else if (c === '"') quoted = true;
    else if (c === "{" || c === "[") depth++;
    else if (c === "}" || c === "]") {
      depth--;
      if (depth === 0) return JSON.parse(code.slice(begin, i + 1));
    }
  }
  throw new Error("unterminated " + variable);
}

// Reads the generated files from disk and validates the bindings they contain.
export function validateGeneratedScreens(outDir: string, files: string[], contract: PanelContract, customRoutes: string[] = []): string[] {
  const errors: string[] = [];
  const registryPath = join(outDir, "registry.ts");
  if (!existsSync(registryPath)) return ["registry.ts: generated registry is missing"];
  const registry = readFileSync(registryPath, "utf8");
  for (const file of files) {
    const target = join(outDir, file);
    if (!existsSync(target)) {
      errors.push(file + ": generated screen is missing");
      continue;
    }
    try {
      const code = readFileSync(target, "utf8");
      const line = code.split("\n").find((l) => l.startsWith("<!-- " + bindingMarker));
      if (!line || !line.endsWith(" -->")) throw new Error("missing contract bindings");
      const spec = JSON.parse(decodeURIComponent(line.slice(5 + bindingMarker.length, -4)));
      errors.push(...validateSpecAgainstContract(spec, contract, file, customRoutes));
      const component = file.replace(/\.svelte$/, "");
      const registryLines = registry.split("\n");
      const lazy = registryLines.includes("const load" + component + " = () => import(" + jsStr("./" + file) + ");");
      if (!lazy && !registry.includes('import ' + component + ' from "./' + file + '";')) {
        errors.push(file + ": generated registry does not import this screen");
      }
      if (spec.route) {
        const binding = lazy ? "load: load" + component + " }," : "component: " + component;
        const entry = registryLines.find((l) => l.includes("route: " + jsStr(spec.route) + ",") && l.includes(binding));
        if (!entry) errors.push(file + ": generated registry route does not match " + spec.route);
      }
      if (code.includes("<List ")) {
        const ds = /const dataset = \$derived\(routeParams\.dataset \|\| ("(?:[^"\\]|\\.)*")\);/.exec(code);
        const col = /const collection = \$derived\(routeParams\.collection \|\| ("(?:[^"\\]|\\.)*")\);/.exec(code);
        if (!ds || !col) throw new Error("cannot read generated list resource");
        const resource = "/r/" + JSON.parse(ds[1]) + "/" + JSON.parse(col[1]);
        if (resource !== spec.route) errors.push(file + ": generated list resource " + resource + " does not match " + spec.route);
        errors.push(...validateSpecAgainstContract({ route: resource }, contract, file));
      } else {
        const actual = {
          route: JSON.parse(/const screenRoute = (.*);/.exec(code)?.[1] ?? '""'),
          customRoute: spec.customRoute,
          data: readJSONObject(code, "screenData"),
          actions: readJSONObject(code, "screenActions"),
        };
        if (actual.route !== spec.route) errors.push(file + ": generated screen route does not match its bindings");
        errors.push(...validateSpecAgainstContract(actual, contract, file, customRoutes));
      }
    } catch (err) {
      errors.push(file + ": " + (err instanceof Error ? err.message : String(err)));
    }
  }
  return [...new Set(errors)];
}

const CORE_SCREEN_RUNTIME: Record<string, { component: string; importPath: string; props: string; routes?: string[] }> = {
  login: { component: "Login", importPath: "../components/Login.svelte", props: "" },
  topbar: { component: "TopBar", importPath: "../components/TopBar.svelte", props: "{onmenu} {onsearch} {menuOpen}" },
  media: { component: "Media", importPath: "../components/Media.svelte", props: "" },
  roles: { component: "Roles", importPath: "../components/Roles.svelte", props: "" },
  profile: { component: "Profile", importPath: "../components/Profile.svelte", props: "{mode}", routes: ["/profile", "/settings"] },
  form: { component: "Form", importPath: "../components/Form.svelte", props: "{dataset} {collection} {id}", routes: ["/r/:dataset/:collection/new", "/r/:dataset/:collection/:id/edit"] },
};

export function compileCoreScreens(screensDir: string, outDir: string, checkOnly = false): { files: string[]; diffs: string[] } {
  const absDir = resolve(screensDir);
  const specFiles = readdirSync(absDir).filter((f) => f.endsWith(".json")).sort();
  const compiled: { id: string; componentName: string; fileName: string; routes: string[]; code: string }[] = [];

  for (const f of specFiles) {
    const specPath = join(absDir, f);
    const spec = JSON.parse(readFileSync(specPath, "utf8"));
    const id = String(spec.id ?? basename(f, ".json"));
    const componentName = toPascal(id) + "Screen";
    const fileName = componentName + ".svelte";
    const rt = CORE_SCREEN_RUNTIME[id];
    if (rt) {
      let script = `  import ${rt.component} from ${jsStr(rt.importPath)};`;
      if (id === "topbar") {
        script += `\n  let { onmenu, onsearch, menuOpen = false }: { onmenu: () => void; onsearch: () => void; menuOpen?: boolean } = $props();`;
      } else if (id === "profile") {
        script = `  import Lazy from "../components/Lazy.svelte";\n  const loadProfile = () => import(${jsStr(rt.importPath)});`;
        script += `\n  let { routeParams = {}, mode: modeProp }: { routeParams?: Record<string, string>; mode?: "profile" | "settings" } = $props();\n  const mode = $derived<"profile" | "settings">(modeProp ?? (routeParams.mode === "settings" ? "settings" : "profile"));`;
      } else if (id === "form") {
        script = `  import Lazy from "../components/Lazy.svelte";\n  const loadForm = () => import(${jsStr(rt.importPath)});`;
        script += `\n  let { routeParams = {}, dataset: dsProp = "", collection: colProp = "", id: idProp = "" }: { routeParams?: Record<string, string>; dataset?: string; collection?: string; id?: string } = $props();\n  const dataset = $derived(dsProp || routeParams.dataset || "");\n  const collection = $derived(colProp || routeParams.collection || "");\n  const id = $derived((idProp || routeParams.id) || undefined);`;
      } else if (id === "login") {
        script += `\n  let {}: { routeParams?: Record<string, string> } = $props();`;
      } else {
        script += `\n  let { routeParams: _routeParams = {} }: { routeParams?: Record<string, string> } = $props();`;
      }
      const code = `<!-- Generated by tools/compose from ${f}. Do not edit by hand. -->
<script lang="ts">
${script}
</script>

<${id === "profile" ? 'Lazy load={loadProfile} props={{ mode }}' : id === "form" ? 'Lazy load={loadForm} props={{ dataset, collection, id }}' : rt.component + (rt.props ? " " + rt.props : "")} />
`;
      const routes = rt.routes ?? (spec.route ? [String(spec.route)] : []);
      compiled.push({ id, componentName, fileName, routes, code });
    } else {
      const c = compileScreen({ specPath, spec });
      compiled.push({ id: c.id, componentName: c.componentName, fileName: c.fileName, routes: c.route ? [c.route] : [], code: c.code });
    }
  }

  const routeEntries: string[] = [];
  for (const c of compiled) {
    if (c.id === "login" || c.id === "topbar") continue;
    for (const r of c.routes) {
      routeEntries.push(`  { id: ${jsStr(c.id)}, route: ${jsStr(r)}, component: ${c.componentName} },`);
    }
  }

  const regLines = [
    "// Generated by tools/compose. Do not edit by hand.",
    'import type { SpecRoute } from "../lib/compose";',
    ...compiled.map((c) => `import ${c.componentName} from "./${c.fileName}";`),
    "",
    `export { ${compiled.map((c) => c.componentName).join(", ")} };`,
    "",
    "export const coreScreens: SpecRoute[] = [",
    ...routeEntries,
    "];",
    "",
  ];

  const expected = new Map<string, string>();
  for (const c of compiled) expected.set(c.fileName, c.code);
  expected.set("registry.ts", regLines.join("\n"));

  const diffs: string[] = [];
  if (!checkOnly) mkdirSync(outDir, { recursive: true });
  for (const [name, content] of expected) {
    const target = join(outDir, name);
    if (checkOnly) {
      if (!existsSync(target) || readFileSync(target, "utf8") !== content) diffs.push(name);
    } else {
      writeFileSync(target, content, "utf8");
    }
  }
  return { files: Array.from(expected.keys()), diffs };
}

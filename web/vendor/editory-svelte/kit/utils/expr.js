/**
 * Tiny attribute-logic helpers used by generated components. One
 * implementation per runtime family keeps every default-resolution decision
 * table byte-identical across React, Svelte, and Vue (mirrors `expr.go`).
 */
export const trimStr = (v) => v === null || v === undefined ? "" : String(v).trim();
export const isSetStr = (v) => trimStr(v) !== "";
export const isSetNum = (v) => (v ?? 0) > 0;
/**
 * `trim(v) === "" ? fallback : trim(v)` — DefaultInputType-style defaults.
 * Generic so enum-typed props keep their literal union through the default.
 */
export const defaultIfEmpty = (v, fallback) => {
    const t = trimStr(v);
    return t === "" ? fallback : t;
};
/** Whitelist: returns `trim(v)` when in `allowed`, otherwise `fallback`. */
export const oneOfOr = (v, fallback, ...allowed) => {
    const t = trimStr(v);
    return allowed.includes(t) ? t : fallback;
};
export const oneOfOrLower = (v, fallback, ...allowed) => {
    const t = trimStr(v).toLowerCase();
    return allowed.includes(t) ? t : fallback;
};
/** Decision table: `mapping[trim(v)] ?? fallback`. */
export const mapOr = (v, mapping, fallback) => mapping[trimStr(v)] ?? fallback;
export const mapOrLower = (v, mapping, fallback) => mapping[trimStr(v).toLowerCase()] ?? fallback;
/** Integer decision table: `mapping[v] ?? fallback`. */
export const intMapOr = (v, mapping, fallback) => mapping[v ?? 0] ?? fallback;
/** Null-safe string equality (both sides normalized to ""). */
export const eqStr = (a, b) => (a ?? "") === (b ?? "");
/** ARIA state stringification: always "true"/"false", never omitted. */
export const boolStr = (v) => v ? "true" : "false";
/** Tri-state ARIA state: "true"/"false" when set, "" when unset (attribute omitted). */
export const optBoolStr = (v) => v === true ? "true" : v === false ? "false" : "";
/** Concatenation of trimmed parts (icon `Prefix + Name`). */
export const concatTrim = (...parts) => parts.map(trimStr).join("");
/** Omit-if-empty attribute value: `""` → `undefined` so the attr is dropped. */
export const orUndef = (v) => {
    const t = trimStr(v);
    return t === "" ? undefined : String(v);
};
/**
 * Sync a form control's live `value` property (never an attribute, so SSR
 * markup is untouched). `undefined` leaves the current selection alone, so
 * the children's initial `selected` state stays in charge. Usable directly as
 * a Svelte action (`use:syncValue={value}`) and from Solid refs / WC renderers.
 */
export function syncValue(node, value) {
    const apply = (v) => {
        if (v !== undefined && v !== null && node.value !== v)
            node.value = v;
    };
    apply(value);
    return { update: apply };
}
const DATA_IMAGE = /^data:image\/(png|jpeg|gif|webp|avif|svg\+xml)[;,]/;
/**
 * URL attribute value: "" for javascript:, vbscript: and data: (ASCII whitespace/control chars removed,
 * case-insensitive). `dataImage` (only `<img src>`) allows data:image/(png|jpeg|gif|webp|avif|svg+xml).
 */
export const safeUrl = (v, dataImage = false) => {
    const k = String(v ?? "").replace(/[\u0000-\u0020]/g, "").toLowerCase();
    return /^(javascript|vbscript|data):/.test(k) && !(dataImage && DATA_IMAGE.test(k)) ? "" : (v ?? "");
};
const URL_KEYS = new Set(["href", "src", "action", "formaction", "poster", "cite", "background", "xlink:href", "xlinkhref"]);
/** An invalid attribute name (empty, ASCII whitespace/control, quotes, <, >, /, =): dropped in every target. */
const INVALID_ATTR_NAME = /[\u0000-\u0020\u007f"'<>/=]/;
/**
 * True when a rest entry must be omitted: an invalid attribute name, an unsafe URL or a blank optional attribute
 * (`value` is never in `blank`).
 */
export function dropRestKey(k, v, rule) {
    if (k === "" || INVALID_ATTR_NAME.test(k))
        return true;
    if (typeof v !== "string")
        return false;
    const key = k.toLowerCase();
    if (rule?.blank?.includes(key) && v.trim() === "")
        return true;
    return v !== "" && URL_KEYS.has(key) && safeUrl(v, rule?.img === true && key === "src") === "";
}
/** Rest props / caller attrs without unsafe URLs and blank optional attributes; identity when clean. */
export function safeRest(rest, rule) {
    const bad = Object.keys(rest).filter((k) => dropRestKey(k, rest[k], rule));
    if (bad.length === 0)
        return rest;
    const out = { ...rest };
    for (const k of bad)
        delete out[k];
    return out;
}

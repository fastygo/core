/**
 * Tiny attribute-logic helpers used by generated components. One
 * implementation per runtime family keeps every default-resolution decision
 * table byte-identical across React, Svelte, and Vue (mirrors `expr.go`).
 */
export declare const trimStr: (v: string | number | null | undefined) => string;
export declare const isSetStr: (v: string | null | undefined) => boolean;
export declare const isSetNum: (v: number | null | undefined) => boolean;
/**
 * `trim(v) === "" ? fallback : trim(v)` — DefaultInputType-style defaults.
 * Generic so enum-typed props keep their literal union through the default.
 */
export declare const defaultIfEmpty: <T extends string>(v: T | null | undefined, fallback: T) => T;
/** Whitelist: returns `trim(v)` when in `allowed`, otherwise `fallback`. */
export declare const oneOfOr: <T extends string>(v: string | null | undefined, fallback: T, ...allowed: T[]) => T;
export declare const oneOfOrLower: <T extends string>(v: string | null | undefined, fallback: T, ...allowed: T[]) => T;
/** Decision table: `mapping[trim(v)] ?? fallback`. */
export declare const mapOr: <T extends string>(v: string | null | undefined, mapping: Record<string, T>, fallback: T) => T;
export declare const mapOrLower: <T extends string>(v: string | null | undefined, mapping: Record<string, T>, fallback: T) => T;
/** Integer decision table: `mapping[v] ?? fallback`. */
export declare const intMapOr: <T extends string>(v: number | null | undefined, mapping: Record<number, T>, fallback: T) => T;
/** Null-safe string equality (both sides normalized to ""). */
export declare const eqStr: (a: string | null | undefined, b: string | null | undefined) => boolean;
/** ARIA state stringification: always "true"/"false", never omitted. */
export declare const boolStr: (v: boolean | null | undefined) => "true" | "false";
/** Tri-state ARIA state: "true"/"false" when set, "" when unset (attribute omitted). */
export declare const optBoolStr: (v: boolean | null | undefined) => "true" | "false" | "";
/** Concatenation of trimmed parts (icon `Prefix + Name`). */
export declare const concatTrim: (...parts: (string | null | undefined)[]) => string;
/** Omit-if-empty attribute value: `""` → `undefined` so the attr is dropped. */
export declare const orUndef: <T extends string>(v: T | null | undefined) => Exclude<T, ""> | undefined;
/**
 * Sync a form control's live `value` property (never an attribute, so SSR
 * markup is untouched). `undefined` leaves the current selection alone, so
 * the children's initial `selected` state stays in charge. Usable directly as
 * a Svelte action (`use:syncValue={value}`) and from Solid refs / WC renderers.
 */
export declare function syncValue(node: {
    value: string;
}, value?: string | null): {
    update(v?: string | null): void;
};
/**
 * URL attribute value: "" for javascript:, vbscript: and data: (ASCII whitespace/control chars removed,
 * case-insensitive). `dataImage` (only `<img src>`) allows data:image/(png|jpeg|gif|webp|avif|svg+xml).
 */
export declare const safeUrl: (v: string | null | undefined, dataImage?: boolean) => string;
/** Per-element rest rule: `img` allows data:image in `src`; `blank` lists optional attrs (lowercase) omitted when blank. */
export type RestRule = {
    readonly img?: boolean;
    readonly blank?: readonly string[];
};
/**
 * True when a rest entry must be omitted: an invalid attribute name, an unsafe URL or a blank optional attribute
 * (`value` is never in `blank`).
 */
export declare function dropRestKey(k: string, v: unknown, rule?: RestRule): boolean;
/** Rest props / caller attrs without unsafe URLs and blank optional attributes; identity when clean. */
export declare function safeRest<T extends object>(rest: T, rule?: RestRule): T;

import type { Field } from "./api";

const pad = (n: number, width = 2) => String(n).padStart(width, "0");

export function isDateOnly(v: unknown): boolean {
  return typeof v === "string" && /^\d{4}-\d{2}-\d{2}$/.test(v);
}

function isTimestamp(v: unknown): v is string {
  return typeof v === "string" && /^\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}/.test(v);
}

/** Pick the input for an inferred date field, respecting the shape of the stored value. */
export function temporalControl(f: Pick<Field, "type" | "control">, original: unknown): string {
  if (f.type === "string" && (f.control === "date" || f.control === "datetime")) {
    if (isDateOnly(original)) return "date";
    if (isTimestamp(original)) return "datetime";
  }
  return f.control;
}

/** Parse a stored value. Values without a timezone (legacy data) are UTC. */
function parseStored(s: string): Date {
  if (isDateOnly(s)) return new Date(s + "T00:00:00Z");
  if (/^\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}(:\d{2}(\.\d+)?)?$/.test(s)) return new Date(s.replace(" ", "T") + "Z");
  return new Date(s);
}

function utcISO(d: Date, keepMillis = true): string {
  const iso = d.toISOString();
  return !keepMillis || d.getUTCMilliseconds() === 0 ? iso.replace(".000Z", "Z") : iso;
}

/** Wall-clock parts of an instant in an IANA time zone, or in the browser zone when none is given. */
function partsIn(d: Date, tz?: string) {
  if (tz) {
    try {
      const f = new Intl.DateTimeFormat("en-US", { timeZone: tz, hourCycle: "h23", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit" });
      const o: Record<string, number> = {};
      for (const p of f.formatToParts(d)) if (p.type !== "literal") o[p.type] = Number(p.value);
      return { y: o.year, mo: o.month, d: o.day, h: o.hour % 24, mi: o.minute, s: o.second };
    } catch {
      // Unknown zone: fall back to the browser zone.
    }
  }
  return { y: d.getFullYear(), mo: d.getMonth() + 1, d: d.getDate(), h: d.getHours(), mi: d.getMinutes(), s: d.getSeconds() };
}

/** Offset of tz from UTC at instant d, in milliseconds. */
function offsetAt(d: Date, tz: string): number {
  const p = partsIn(d, tz);
  const asUTC = Date.UTC(p.y, p.mo - 1, p.d, p.h, p.mi, p.s);
  return asUTC - Math.floor(d.getTime() / 1000) * 1000;
}

/** Stored UTC -> value for <input type="datetime-local"> in the profile time zone (browser zone when empty). */
export function toLocalInput(v: unknown, tz?: string): string {
  if (v === null || v === undefined || v === "") return "";
  const s = String(v);
  const d = parseStored(s);
  if (Number.isNaN(d.getTime())) return s;
  if (tz) {
    const p = partsIn(d, tz);
    return pad(p.y, 4) + "-" + pad(p.mo) + "-" + pad(p.d) + "T" + pad(p.h) + ":" + pad(p.mi);
  }
  return pad(d.getFullYear(), 4) + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate()) + "T" + pad(d.getHours()) + ":" + pad(d.getMinutes());
}

/** Value of <input type="datetime-local"> in the profile time zone -> UTC ISO 8601 with Z. */
export function fromLocalInput(v: unknown, tz?: string): unknown {
  if (v === null || v === undefined || v === "") return v ?? "";
  const s = String(v);
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::(\d{2})(?:\.(\d+))?)?$/.exec(s);
  if (!m) return s;
  if (tz) {
    try {
      const wall = Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]), Number(m[4]), Number(m[5]), Number(m[6] ?? 0), Number((m[7] ?? "").padEnd(3, "0").slice(0, 3)));
      let utc = wall - offsetAt(new Date(wall), tz);
      utc = wall - offsetAt(new Date(utc), tz);
      return utcISO(new Date(utc));
    } catch {
      // Unknown zone: fall back to the browser zone.
    }
  }
  const d = new Date(0);
  d.setFullYear(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  d.setHours(Number(m[4]), Number(m[5]), Number(m[6] ?? 0), Number((m[7] ?? "").padEnd(3, "0").slice(0, 3)));
  if (Number.isNaN(d.getTime())) return s;
  return utcISO(d);
}

/** Convert a form value for saving, preserving seconds when the user did not change the input. */
export function saveDateTime(v: unknown, original?: unknown, tz?: string): unknown {
  if (typeof original === "string" && original !== "" && v === toLocalInput(original, tz)) {
    const d = parseStored(original);
    if (!Number.isNaN(d.getTime())) return utcISO(d);
  }
  return fromLocalInput(v, tz);
}

/** Render a field value without shifting wall-clock datetime fields between time zones. */
export function fieldDateTimeInput(f: Pick<Field, "type">, v: unknown, tz?: string): string {
  if (f.type === "datetime" && typeof v === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(v)) return v;
  return toLocalInput(v, tz);
}

/** Serialize according to the Entity v3 field type. */
export function saveFieldDateTime(f: Pick<Field, "type">, v: unknown, original?: unknown, tz?: string): unknown {
  if (f.type === "datetime") {
    if (typeof v !== "string") return v;
    const m = /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}):00(?:\.0+)?$/.exec(v);
    return m ? m[1] : v;
  }
  const saved = saveDateTime(v, original, tz);
  if (f.type === "timestamp" && typeof saved === "string") {
    return saved.replace(/\.\d+Z$/, "Z");
  }
  return saved;
}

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

/** Stored UTC -> value for <input type="datetime-local"> in the browser's local time zone. */
export function toLocalInput(v: unknown): string {
  if (v === null || v === undefined || v === "") return "";
  const s = String(v);
  const d = parseStored(s);
  if (Number.isNaN(d.getTime())) return s;
  return pad(d.getFullYear(), 4) + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate()) + "T" + pad(d.getHours()) + ":" + pad(d.getMinutes());
}

/** Value of <input type="datetime-local"> -> UTC ISO 8601 with Z. */
export function fromLocalInput(v: unknown): unknown {
  if (v === null || v === undefined || v === "") return v ?? "";
  const s = String(v);
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::(\d{2})(?:\.(\d+))?)?$/.exec(s);
  if (!m) return s;
  const d = new Date(0);
  d.setFullYear(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  d.setHours(Number(m[4]), Number(m[5]), Number(m[6] ?? 0), Number((m[7] ?? "").padEnd(3, "0").slice(0, 3)));
  if (Number.isNaN(d.getTime())) return s;
  return utcISO(d);
}

/** Convert a form value for saving, preserving seconds when the user did not change the input. */
export function saveDateTime(v: unknown, original?: unknown): unknown {
  if (typeof original === "string" && original !== "" && v === toLocalInput(original)) {
    const d = parseStored(original);
    if (!Number.isNaN(d.getTime())) return utcISO(d);
  }
  return fromLocalInput(v);
}

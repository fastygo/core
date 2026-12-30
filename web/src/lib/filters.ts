import type { Field } from "./api";

export function listFilterFields(fields: Field[]): Field[] {
  const selected = fields.filter(
    (f) => f.filterable === true || ["enum", "boolean", "belongsTo"].includes(f.control) || ["status", "kind"].includes(f.name) || ["date", "datetime"].includes(f.control) || f.name.endsWith("At"),
  );
  if (!selected.some((f) => f.filterOrder !== undefined)) return selected;
  return selected
    .map((f, i) => ({ f, i }))
    .sort((a, b) => {
      const x = a.f.filterOrder ?? Number.POSITIVE_INFINITY;
      const y = b.f.filterOrder ?? Number.POSITIVE_INFINITY;
      if (x === y) return a.i - b.i;
      return x < y ? -1 : 1;
    })
    .map(({ f }) => f);
}

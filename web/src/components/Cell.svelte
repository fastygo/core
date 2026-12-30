<script lang="ts">
  import type { Field, Row } from "../lib/api";
  import { app, t } from "../lib/state.svelte";
  import { href } from "../lib/router.svelte";
  import { formatMoney } from "../lib/money";
  import { isDateOnly } from "../lib/temporal";

  let { row, field, dataset, ontoggle, editable = false }: { row: Row; field: Field; dataset: string; ontoggle?: (v: boolean) => void; editable?: boolean } = $props();
  const v = $derived(row.data[field.name]);
  const label = $derived(row.data[field.name + "__label"]);

  function fmt(x: unknown): string {
    if (x === null || x === undefined || x === "") return t("none");
    if (Array.isArray(x)) return x.join(", ");
    if (typeof x === "object") return JSON.stringify(x);
    return String(x);
  }
  function money(n: number): string {
    const amount = field.type === "money" ? n / 100 : n;
    return formatMoney(amount, row.data.currency, app.locale);
  }
  function fmtDate(x: string, withTime: boolean): string {
    // Plain YYYY-MM-DD dates are parsed as local dates to avoid a timezone day shift.
    const d = /^\d{4}-\d{2}-\d{2}$/.test(x) ? new Date(x + "T00:00:00") : new Date(x);
    if (Number.isNaN(d.getTime())) return x;
    return withTime ? d.toLocaleString(app.locale, { dateStyle: "short", timeStyle: "short" }) : d.toLocaleDateString(app.locale);
  }
  const tone = (x: unknown) => {
    const s = String(x).toLowerCase();
    if (["won", "done", "paid", "active", "published", "closed", "resolved"].includes(s)) return "positive";
    if (["lost", "failed", "cancelled", "rejected"].includes(s)) return "danger";
    return "";
  };
</script>

{#if field.column === "toggle"}
  <button type="button" role="switch" aria-checked={v === true ? "true" : "false"} aria-label={field.label} disabled={!editable || !ontoggle} onclick={() => ontoggle?.(!(v === true))}></button>
{:else if field.column === "badge"}
  {#if v === null || v === undefined || v === ""}<span class="muted">{t("none")}</span>{:else}<span class="badge {tone(v)}">{fmt(v)}</span>{/if}
{:else if field.column === "belongsTo"}
  {#if v}<a href={href("/r/" + dataset + "/" + field.target + "/" + v)}>{label ?? fmt(v)}</a>{:else}<span class="muted">{t("none")}</span>{/if}
{:else if field.column === "manyToMany"}
  {fmt(label ?? v)}
{:else if field.column === "money"}
  {typeof v === "number" ? money(v) : fmt(v)}
{:else if field.column === "number"}
  {typeof v === "number" ? v.toLocaleString(app.locale) : fmt(v)}
{:else if field.column === "date"}
  {v ? fmtDate(String(v), false) : t("none")}
{:else if field.column === "datetime"}
  {v ? fmtDate(String(v), !isDateOnly(v)) : t("none")}
{:else if typeof v === "boolean"}
  {v ? t("yes") : t("no")}
{:else}
  {fmt(v)}
{/if}

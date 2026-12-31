<script lang="ts">
  import { base, localizedValue, type Field, type Row } from "../lib/api";
  import { app, t, formatDateTime } from "../lib/state.svelte";
  import { localizeValue } from "../lib/i18n";
  import { href } from "../lib/router.svelte";
  import { formatMoney } from "../lib/money";
  import { isDateOnly } from "../lib/temporal";

  let { row, field, dataset, ontoggle, editable = false }: { row: Row; field: Field; dataset: string; ontoggle?: (v: boolean) => void; editable?: boolean } = $props();
  const rawV = $derived(row.data[field.name]);
  const v = $derived(field.translatable ? localizedValue(rawV, app.locale) : rawV);
  const label = $derived(row.data[field.name + "__label"]);

  function fmt(x: unknown): string {
    if (x === null || x === undefined || x === "") return t("none");
    if (Array.isArray(x)) return x.join(", ");
    if (typeof x === "object") return JSON.stringify(x);
    return String(x);
  }
  // format from resource metadata decides rendering; the column renderer is the fallback.
  const kind = $derived(field.format ?? (field.column === "money" || field.column === "date" || field.column === "datetime" ? field.column : ""));
  function money(n: number): string {
    const amount = field.type === "money" ? n / 100 : n;
    return formatMoney(amount, row.data[field.currencyField || "currency"], app.locale);
  }
  function fmtDate(x: string, withTime: boolean): string {
    if (field.type === "datetime" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(x)) {
      return new Date(x + ":00Z").toLocaleString(app.locale, { dateStyle: "short", timeStyle: "short", timeZone: "UTC" });
    }
    // Plain YYYY-MM-DD dates are parsed as local dates to avoid a timezone day shift.
    const d = /^\d{4}-\d{2}-\d{2}$/.test(x) ? new Date(x + "T00:00:00") : new Date(x);
    if (Number.isNaN(d.getTime())) return x;
    if (!withTime) return d.toLocaleDateString(app.locale);
    // Timestamps use the shared short datetime form in the profile timezone.
    return formatDateTime(d, app.locale);
  }
  // Phones, emails, codes and IDs stay left-to-right inside RTL pages.
  const ltr = $derived(
    field.type === "email" || field.control === "email" ||
    /(phone|mobile|^tel$|email|code|uuid|sku|slug|token|digest|iban)/i.test(field.name) ||
    /(^|[A-Z_])id$/i.test(field.name) || field.name === "id",
  );
  const tone = (x: unknown) => {
    const s = String(x).toLowerCase();
    if (["won", "done", "paid", "active", "published", "closed", "resolved"].includes(s)) return "positive";
    if (["lost", "failed", "cancelled", "rejected"].includes(s)) return "danger";
    return "";
  };
</script>

{#if ltr && v !== null && v !== undefined && v !== ""}<bdi dir="ltr" class="ltr">{#if field.column === "toggle"}
  <button type="button" role="switch" aria-checked={v === true ? "true" : "false"} aria-label={field.label} disabled={!editable || !ontoggle} onclick={() => ontoggle?.(!(v === true))}></button>
{:else if field.column === "badge"}
  {#if v === null || v === undefined || v === ""}<span class="muted">{t("none")}</span>{:else}<span class="badge {tone(v)}">{localizeValue(app.locale, fmt(v))}</span>{/if}
{:else if field.column === "belongsTo"}
  {#if v}<a href={href("/r/" + dataset + "/" + field.target + "/" + v)}>{label ?? fmt(v)}</a>{:else}<span class="muted">{t("none")}</span>{/if}
{:else if field.column === "manyToMany"}
  {fmt(label ?? v)}
{:else if field.column === "media"}
  {#if v}<a href={base + "/api/uploads/" + v}>{String(v).slice(0, 12)}</a>{:else}<span class="muted">{t("none")}</span>{/if}
{:else if field.column === "gallery"}
  {#if Array.isArray(rawV) && rawV.length}
    <span class="row" style="gap: 4px">
      {#each rawV.slice(0, 3) as d}<img src={base + "/api/uploads/" + d} alt="" style="width: 24px; height: 24px; object-fit: cover; border-radius: 4px" />{/each}
      {#if rawV.length > 3}<span class="badge">+{rawV.length - 3}</span>{/if}
    </span>
  {:else}<span class="muted">{t("none")}</span>{/if}
{:else if field.column === "repeater"}
  {#if Array.isArray(rawV) && rawV.length}<span class="badge">{rawV.length} {t("items")}</span>{:else}<span class="muted">{t("none")}</span>{/if}
{:else if field.column === "markdown"}
  {#if v}<span class="muted">{String(v).replace(/[#*`]/g, "").slice(0, 80)}</span>{:else}<span class="muted">{t("none")}</span>{/if}
{:else if kind === "money" && !["toggle", "badge", "belongsTo", "manyToMany", "media"].includes(field.column)}
  <span class="money">{typeof v === "number" ? money(v) : fmt(v)}</span>
{:else if field.column === "number"}
  {typeof v === "number" ? v.toLocaleString(app.locale) : fmt(v)}
{:else if kind === "date" && !["toggle", "badge", "belongsTo", "manyToMany", "media", "number"].includes(field.column)}
  {v ? fmtDate(String(v), false) : t("none")}
{:else if kind === "datetime" && !["toggle", "badge", "belongsTo", "manyToMany", "media", "number"].includes(field.column)}
  {v ? fmtDate(String(v), !isDateOnly(v)) : t("none")}
{:else if typeof v === "boolean"}
  {v ? t("yes") : t("no")}
{:else}
  {fmt(v)}
{/if}</bdi>{:else}

{#if field.column === "toggle"}
  <button type="button" role="switch" aria-checked={v === true ? "true" : "false"} aria-label={field.label} disabled={!editable || !ontoggle} onclick={() => ontoggle?.(!(v === true))}></button>
{:else if field.column === "badge"}
  {#if v === null || v === undefined || v === ""}<span class="muted">{t("none")}</span>{:else}<span class="badge {tone(v)}">{localizeValue(app.locale, fmt(v))}</span>{/if}
{:else if field.column === "belongsTo"}
  {#if v}<a href={href("/r/" + dataset + "/" + field.target + "/" + v)}>{label ?? fmt(v)}</a>{:else}<span class="muted">{t("none")}</span>{/if}
{:else if field.column === "manyToMany"}
  {fmt(label ?? v)}
{:else if field.column === "media"}
  {#if v}<a href={base + "/api/uploads/" + v}>{String(v).slice(0, 12)}</a>{:else}<span class="muted">{t("none")}</span>{/if}
{:else if field.column === "gallery"}
  {#if Array.isArray(rawV) && rawV.length}
    <span class="row" style="gap: 4px">
      {#each rawV.slice(0, 3) as d}<img src={base + "/api/uploads/" + d} alt="" style="width: 24px; height: 24px; object-fit: cover; border-radius: 4px" />{/each}
      {#if rawV.length > 3}<span class="badge">+{rawV.length - 3}</span>{/if}
    </span>
  {:else}<span class="muted">{t("none")}</span>{/if}
{:else if field.column === "repeater"}
  {#if Array.isArray(rawV) && rawV.length}<span class="badge">{rawV.length} {t("items")}</span>{:else}<span class="muted">{t("none")}</span>{/if}
{:else if field.column === "markdown"}
  {#if v}<span class="muted">{String(v).replace(/[#*`]/g, "").slice(0, 80)}</span>{:else}<span class="muted">{t("none")}</span>{/if}
{:else if kind === "money" && !["toggle", "badge", "belongsTo", "manyToMany", "media"].includes(field.column)}
  <span class="money">{typeof v === "number" ? money(v) : fmt(v)}</span>
{:else if field.column === "number"}
  {typeof v === "number" ? v.toLocaleString(app.locale) : fmt(v)}
{:else if kind === "date" && !["toggle", "badge", "belongsTo", "manyToMany", "media", "number"].includes(field.column)}
  {v ? fmtDate(String(v), false) : t("none")}
{:else if kind === "datetime" && !["toggle", "badge", "belongsTo", "manyToMany", "media", "number"].includes(field.column)}
  {v ? fmtDate(String(v), !isDateOnly(v)) : t("none")}
{:else if typeof v === "boolean"}
  {v ? t("yes") : t("no")}
{:else}
  {fmt(v)}
{/if}
{/if}

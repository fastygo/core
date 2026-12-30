<script lang="ts">
  import Icon from "../lib/Icon.svelte";
  import { api, type Resource } from "../lib/api";
  import { app, t, formatDateTime } from "../lib/state.svelte";
  import { formatMoneyTotal } from "../lib/money";
  import { href } from "../lib/router.svelte";

  let stats = $state<{ resource: Resource; count: number; sum?: number; sumField?: string; sumByCurrency?: Record<string, number> }[]>([]);
  let labels = $state<string[]>([]);
  let series = $state<Record<string, number[]>>({});
  let breakdown = $state<{ resource: Resource; field: string; items: { value: string; count: number }[] }[]>([]);
  let activity = $state<{ at: string; actor: string; collection: string; recordId: string; action: string }[]>([]);
  let error = $state("");

  $effect(() => {
    api("/dashboard").then((d) => {
      stats = d.stats ?? [];
      labels = d.labels ?? [];
      series = d.series ?? {};
      breakdown = d.breakdown ?? [];
      activity = d.activity ?? [];
    }).catch((e) => (error = e.message));
  });

  // Line chart of all resources together, drawn as inline SVG (no chart library).
  // The viewBox matches the rendered width so one unit is one pixel: fixed 240px height, 12px labels.
  let chartW = $state(640);
  // Fractional width, so the viewBox matches the rendered box exactly and 12px labels stay 12px.
  function measure(node: HTMLElement) {
    const ro = new ResizeObserver(() => { chartW = node.getBoundingClientRect().width; });
    ro.observe(node);
    chartW = node.getBoundingClientRect().width;
    return () => ro.disconnect();
  }
  const line = $derived.by(() => {
    const n = labels.length;
    const totals = labels.map((_, i) => Object.values(series).reduce((s, arr) => s + (arr[i] ?? 0), 0));
    const max = Math.max(1, ...totals);
    const w = Math.max(240, chartW), h = 240, pad = 40;
    const pts = totals.map((v, i) => [pad + (i * (w - pad * 2)) / Math.max(1, n - 1), h - pad - (v * (h - pad * 2)) / max]);
    return { pts, max, w, h, path: pts.map((p, i) => (i ? "L" : "M") + p[0].toFixed(1) + " " + p[1].toFixed(1)).join(" ") };
  });
  function dayLabel(v: string | undefined) {
    if (!v) return "";
    const d = new Date(v + (v.length === 10 ? "T00:00:00" : ""));
    return Number.isNaN(d.getTime()) ? v : formatDateTime(d, app.locale, { month: "short", day: "numeric" });
  }
  function sumText(s: (typeof stats)[number]): string {
    const f = s.resource.fields.find((x) => x.name === s.sumField);
    if (f?.column === "money") return formatMoneyTotal(s.sum ?? 0, s.sumByCurrency, f.type, app.locale);
    return (s.sum ?? 0).toLocaleString(app.locale);
  }
  const bars = $derived(breakdown[0]);
  const barMax = $derived(Math.max(1, ...(bars?.items ?? []).map((b) => b.count)));
</script>

<div class="page-head"><h1>{t("dashboard")}</h1></div>
{#if error}<div class="card empty" role="alert">{error}</div>{/if}
<div class="stats">
  {#each stats as s}
    <a class="card stat" href={href("/r/" + s.resource.dataset + "/" + s.resource.collection)}>
      <span class="muted row"><Icon name="database" small />{s.resource.label}</span>
      <span class="value">{s.count.toLocaleString(app.locale)}</span>
      {#if s.sum !== undefined}<span class="muted">Σ {s.sumField}: {sumText(s)}</span>{/if}
    </a>
  {/each}
</div>
<div class="charts">
  <section class="card chart">
    <div class="card-head"><h2>{t("byDay")}</h2></div>
    <div class="card-body"><div class="chart-plot" {@attach measure}>
      <svg viewBox={"0 0 " + line.w + " " + line.h} role="img" aria-label={t("byDay")}>
        <line x1="40" x2={line.w - 40} y1={line.h - 40} y2={line.h - 40} stroke="var(--border)" />
        <path d={line.path} fill="none" stroke="var(--chart-1)" stroke-width="2" />
        {#each line.pts as p}<circle cx={p[0]} cy={p[1]} r="3" fill="var(--chart-2)" />{/each}
        <text x="40" y="24" fill="var(--muted-foreground)" font-size="12">{line.max}</text>
        <text x="40" y={line.h - 16} fill="var(--muted-foreground)" font-size="12">{dayLabel(labels[0])}</text>
        <text x={line.w - 40} y={line.h - 16} text-anchor="end" fill="var(--muted-foreground)" font-size="12">{dayLabel(labels[labels.length - 1])}</text>
      </svg>
      </div>
    </div>
    <div class="chart-legend"><span><span class="swatch" style="background: var(--chart-1)"></span>{t("byDay")}</span></div>
  </section>
  <section class="card">
    <div class="card-head"><h2>{bars ? bars.resource.label + " · " + bars.field : t("resources")}</h2></div>
    <div class="card-body stack" style="gap: 8px">
      {#each bars?.items ?? [] as b}
        <div>
          <div class="row"><span>{b.value || t("none")}</span><span class="muted" style="margin-left: auto">{b.count}</span></div>
          <div style="height: 8px; background: var(--muted); border-radius: 4px"><div style={"height: 8px; border-radius: 4px; background: var(--chart-2); width: " + (b.count * 100) / barMax + "%"}></div></div>
        </div>
      {/each}
    </div>
  </section>
</div>
<section class="card">
  <div class="card-head"><h2>{t("recentActivity")}</h2></div>
  <div class="table-wrap">
    <table class="data">
      <tbody>
        {#each activity as a}
          <tr><td class="muted">{formatDateTime(a.at, app.locale)}</td><td>{a.actor}</td><td><span class="badge">{a.action}</span></td><td>{a.collection}</td><td>{a.recordId}</td></tr>
        {:else}
          <tr><td><div class="empty"><Icon name="history" />{t("noActivity")}</div></td></tr>
        {/each}
      </tbody>
    </table>
  </div>
</section>

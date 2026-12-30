<script lang="ts">
  // Spec-driven DashboardWidget (packages/specs/design/components/dashboard-widget.json, chart.json, skeleton.json).
  import type { Snippet } from "svelte";
  import { t } from "../lib/state.svelte";

  export type ChartBucket = { key: string; label?: string; value: number; text?: string };

  let {
    id,
    title,
    variant = "chart",
    status = "ready",
    error = "",
    empty = false,
    buckets = [],
    onretry,
    viewAllHref = "",
    children,
  }: {
    id: string;
    title: string;
    variant?: "chart" | "trend" | "table" | "stat";
    status?: "loading" | "ready" | "error";
    error?: string;
    empty?: boolean;
    buckets?: ChartBucket[];
    onretry?: () => void;
    viewAllHref?: string;
    children?: Snippet;
  } = $props();

  const titleId = $derived("widget-title-" + id);
  const maxVal = $derived(Math.max(1, ...buckets.map((b) => Math.abs(b.value || 0))));
  const chartColors = ["var(--chart-1)", "var(--chart-2)", "var(--chart-3)", "var(--chart-4)", "var(--chart-5)"];
</script>

<section class="card spec-widget" role="region" aria-labelledby={titleId}>
  <div class="card-head">
    <h2 id={titleId} class="spec-widget-title">{title}</h2>
    {#if viewAllHref}
      <a href={viewAllHref} style="margin-inline-start: auto">{t("viewAll")}</a>
    {/if}
  </div>
  {#if status === "error"}
    <div class="card-body" role="alert">
      {t("widgetError")}
      {#if onretry}<button type="button" onclick={onretry}>{t("retry")}</button>{/if}
    </div>
  {:else if status !== "ready"}
    <div class="card-body stack" aria-busy="true" style="gap: 8px">
      {#if variant === "table"}
        <div class="skeleton skeleton-table" aria-hidden="true"></div>
        <div class="skeleton skeleton-table" aria-hidden="true"></div>
        <div class="skeleton skeleton-table" aria-hidden="true"></div>
      {:else}
        <div class="skeleton skeleton-block" style="height: var(--size-chart-height)" aria-hidden="true"></div>
        <div class="skeleton skeleton-line" style="width: 60%" aria-hidden="true"></div>
      {/if}
    </div>
  {:else if empty}
    <div class="card-body muted">{t("widgetEmpty")}</div>
  {:else if children}
    {@render children()}
  {:else if buckets.length}
    <div class="card-body">
      <div class="chart-plot">
        <svg viewBox="0 0 480 240" role="img" aria-label={title}>
          <line x1="32" x2="464" y1="208" y2="208" stroke="var(--border)" />
          {#if variant === "trend"}
            {@const pts = buckets.map((b, i) => [
              32 + (i * 432) / Math.max(1, buckets.length - 1),
              208 - (Math.abs(b.value) * 176) / maxVal,
            ])}
            <path
              d={pts.map((p, i) => (i ? "L" : "M") + p[0].toFixed(1) + " " + p[1].toFixed(1)).join(" ")}
              fill="none"
              stroke="var(--chart-1)"
              stroke-width="2"
            />
            {#each pts as p, i}
              <circle cx={p[0]} cy={p[1]} r="4" fill={chartColors[i % 5]} />
            {/each}
          {:else}
            {@const barW = Math.max(12, Math.min(48, 380 / Math.max(1, buckets.length) - 8))}
            {@const step = 432 / Math.max(1, buckets.length)}
            {#each buckets as b, i}
              {@const h = (Math.abs(b.value) * 176) / maxVal}
              <rect
                x={32 + i * step + (step - barW) / 2}
                y={208 - h}
                width={barW}
                height={Math.max(2, h)}
                rx="4"
                fill={chartColors[i % 5]}
              />
            {/each}
          {/if}
        </svg>
      </div>
    </div>
    <div class="chart-legend">
      {#each buckets as b, i}
        <span class="legend-item">
          <span class={"swatch swatch-" + ((i % 5) + 1)}></span>
          <span>{b.label ?? b.key}{b.text ? ": " + b.text : ""}</span>
        </span>
      {/each}
    </div>
  {/if}
</section>

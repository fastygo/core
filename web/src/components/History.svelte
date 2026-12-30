<script lang="ts">
  // Spec-driven History component (packages/specs/design/components/history.json).
  import Icon from "../lib/Icon.svelte";
  import { localizeLabel } from "../lib/i18n";
  import { app, t, formatDateTime } from "../lib/state.svelte";
  import type { Field } from "../lib/api";

  export type HistoryEntry = {
    id: number;
    at: string;
    actor: string;
    action: string;
    before?: Record<string, any>;
    after?: Record<string, any>;
  };

  let {
    entries = [],
    state = "ready",
    fields = [],
    title,
    onretry,
  }: {
    entries?: HistoryEntry[];
    state?: "loading" | "ready" | "error";
    fields?: Field[];
    title?: string;
    onretry?: () => void;
  } = $props();

  const titleId = "history-title-" + Math.random().toString(36).slice(2, 8);

  function historyAction(a: string) {
    const k = "historyAction_" + a.replace(/\s+/g, "_");
    const tr = t(k as any);
    return tr === k ? a : tr;
  }

  function fieldLabel(k: string) {
    const f = fields.find((x) => x.name === k);
    return localizeLabel(app.locale, f?.label || k);
  }

  function isRedacted(v: any): boolean {
    return Boolean(v && typeof v === "object" && v.changed);
  }

  type DiffRow = {
    entry: HistoryEntry;
    field: string;
    before: string;
    after: string;
    redacted: boolean;
  };

  const rows = $derived.by(() => {
    const out: DiffRow[] = [];
    for (const h of entries) {
      const keys = Array.from(new Set([...Object.keys(h.before ?? {}), ...Object.keys(h.after ?? {})]));
      const changed = keys.filter(
        (k) =>
          JSON.stringify(h.before?.[k]) !== JSON.stringify(h.after?.[k]) ||
          isRedacted(h.after?.[k]) ||
          isRedacted(h.before?.[k]),
      );
      if (!changed.length) {
        out.push({ entry: h, field: historyAction(h.action), before: t("none"), after: t("none"), redacted: false });
        continue;
      }
      for (const k of changed) {
        const b = h.before?.[k];
        const a = h.after?.[k];
        const redacted = isRedacted(a) || isRedacted(b);
        out.push({
          entry: h,
          field: fieldLabel(k),
          before: redacted ? t("changed") : b === undefined || b === null ? t("none") : JSON.stringify(b),
          after: redacted ? t("changed") : a === undefined || a === null ? t("none") : JSON.stringify(a),
          redacted,
        });
      }
    }
    return out;
  });
</script>

<section class="card" role="region" aria-labelledby={titleId}>
  <div class="card-head">
    <h2 id={titleId}>{title || t("history")}</h2>
    {#if state === "ready"}<span class="badge">{entries.length}</span>{/if}
  </div>
  {#if state === "loading"}
    <div class="card-body stack" aria-busy="true" style="gap: 8px">
      <div class="skeleton skeleton-table" aria-hidden="true"></div>
      <div class="skeleton skeleton-table" aria-hidden="true"></div>
      <div class="skeleton skeleton-table" aria-hidden="true"></div>
    </div>
  {:else if state === "error"}
    <div class="card-body" role="alert">
      {t("historyError")}
      {#if onretry}<button type="button" onclick={onretry}>{t("retry")}</button>{/if}
    </div>
  {:else if !entries.length}
    <div class="card-body muted">{t("historyEmpty")}</div>
  {:else}
    <div class="table-wrap">
      <table class="data history">
        <thead>
          <tr>
            <th>{t("historyField")}</th>
            <th>{t("historyBefore")}</th>
            <th>{t("historyAfter")}</th>
            <th>{t("historyWho")}</th>
            <th>{t("historyWhen")}</th>
          </tr>
        </thead>
        <tbody>
          {#each rows as r}
            <tr>
              <td>{r.field}</td>
              <td class="muted history-diff">
                {#if r.redacted}
                  <span class="pii-lock" aria-hidden="true"><Icon name="lock" small /></span><span class="sr-only">{t("historyRedacted")}</span>{r.before}
                {:else}
                  {r.before}
                {/if}
              </td>
              <td class="muted history-diff">
                {#if r.redacted}
                  <span class="pii-lock" aria-hidden="true"><Icon name="lock" small /></span><span class="sr-only">{t("historyRedacted")}</span>{r.after}
                {:else}
                  {r.after}
                {/if}
              </td>
              <td>{r.entry.actor}</td>
              <td class="muted">{formatDateTime(r.entry.at, app.locale)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>

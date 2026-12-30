<script lang="ts">
  import Icon from "../lib/Icon.svelte";
  import Cell from "./Cell.svelte";
  import { temporalControl, toLocalInput, saveDateTime } from "../lib/temporal";
  import { api, base, renderMarkdown, localizedValue, ApiError, type Resource, type ResourceAction, type Row } from "../lib/api";
  import { app, t, toast, can, loadMeta, formatDateTime } from "../lib/state.svelte";
  import { navigate, href } from "../lib/router.svelte";

  let { dataset, collection, id }: { dataset: string; collection: string; id: string } = $props();
  const rk = $derived(dataset + "/" + collection);
  let resource = $state<Resource | null>(null);
  let record = $state<Row | null>(null);
  let related = $state<{ resource: Resource; field: string; records: Row[]; total: number }[]>([]);
  let error = $state("");
  let history = $state<{ id: number; at: string; actor: string; action: string; before?: Record<string, any>; after?: Record<string, any> }[]>([]);
  let historyState = $state<"loading" | "ready" | "error">("loading");
  let historyTick = $state(0);
  $effect(() => {
    const d = dataset, c = collection, rid = id;
    editing;
    historyTick;
    historyState = "loading";
    api("/resources/" + d + "/" + c + "/records/" + rid + "/history")
      .then((out) => { history = out.history ?? []; historyState = "ready"; })
      .catch(() => { history = []; historyState = "error"; });
  });
  let editing = $state<string | null>(null);
  let lightbox = $state<string | null>(null);
  let activeAction = $state<ResourceAction | null>(null);
  let actionInput = $state<Record<string, any>>({});
  let actionBusy = $state(false);
  async function triggerRowAction(a: ResourceAction) {
    if (a.fields?.length) { activeAction = a; actionInput = {}; return; }
    if (a.confirm && !confirm(a.confirm)) return;
    await runRowAction(a, {});
  }
  async function runRowAction(a: ResourceAction, input: Record<string, any>) {
    actionBusy = true;
    try {
      const out = await api("/resources/" + rk + "/records/" + id + "/actions/" + encodeURIComponent(a.name), { method: "POST", json: { input } });
      toast(out.message || t("saved"));
      activeAction = null;
      await load();
    } catch (e) { toast(e instanceof Error ? e.message : String(e), true); } finally { actionBusy = false; }
  }
  let draft = $state<any>("");

  async function load() {
    error = "";
    try {
      const out = await api("/resources/" + rk + "/records/" + id);
      resource = out.resource;
      record = out.record;
      related = out.related ?? [];
    } catch (e) {
      error = e instanceof ApiError ? e.message : String(e);
    }
  }
  $effect(() => {
    dataset; collection; id;
    load();
  });

  async function saveInline(f: string) {
    try {
      const field = resource?.fields.find((x) => x.name === f);
      const original = record!.data[f];
      let value = field && temporalControl(field, original) === "datetime" ? saveDateTime(draft, original, app.timezone) : draft;
      if (field?.type === "money" && draft !== "" && draft !== null && !Number.isNaN(Number(String(draft).replace(",", ".")))) value = Math.round(Number(String(draft).replace(",", ".")) * 100);
      await api("/resources/" + rk + "/records/" + id, { method: "PATCH", json: { version: record!.version, data: { [f]: value } } });
      editing = null;
      toast(t("saved"));
      await load();
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), true);
    }
  }
  async function remove() {
    if (!confirm(t("confirmDelete"))) return;
    try {
      await api("/resources/" + rk + "/records/" + id, { method: "DELETE" });
      toast(t("deleted"));
      await loadMeta();
      navigate("/r/" + rk);
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), true);
    }
  }
  function relatedTitle(res: Resource, row: Row, name: string): string {
    const v = row.data[name + "__label"] ?? row.data[name];
    if (v === null || v === undefined || v === "") return row.id;
    return Array.isArray(v) ? v.join(", ") : String(v);
  }

  const title = $derived(record && resource ? (record.data[resource.titleField + "__label"] ?? record.data[resource.titleField] ?? record.id) : "");
  function historyAction(a: string) {
    const k = "historyAction_" + a.replace(/\s+/g, "_");
    const tr = t(k as any);
    return tr === k ? a : tr;
  }
  function fieldLabel(k: string) {
    const f = resource?.fields.find((x) => x.name === k);
    return f?.label || k;
  }
  function historyDiff(h: { before?: Record<string, any>; after?: Record<string, any> }) {
    const keys = Array.from(new Set([...Object.keys(h.before ?? {}), ...Object.keys(h.after ?? {})]));
    return keys
      .filter((k) => JSON.stringify(h.before?.[k]) !== JSON.stringify(h.after?.[k]) || (h.after?.[k] && typeof h.after[k] === "object" && h.after[k].changed))
      .map((k) => {
        const label = fieldLabel(k);
        const a = h.after?.[k];
        const b = h.before?.[k];
        if ((a && typeof a === "object" && a.changed) || (b && typeof b === "object" && b.changed)) return label + ": " + t("changed");
        return label + ": " + JSON.stringify(b ?? null) + " → " + JSON.stringify(a ?? null);
      })
      .join(", ");
  }
</script>

{#if error}
  <div class="card empty" role="alert">{error}</div>
{:else if resource && record}
  <div class="crumbs"><a href={href("/r/" + rk)}>{resource.label}</a><span>/</span><span>{title}</span></div>
  <div class="page-head">
    <h1>{title}</h1>
    {#each (resource.actions ?? []).filter((a) => a.scope === "row") as a}
      <button class={a.tone === "danger" ? "danger" : a.tone === "primary" ? "primary" : ""} onclick={() => triggerRowAction(a)}>{a.label}</button>
    {/each}
    {#if can(rk, "delete")}<button class="danger" onclick={remove}><Icon name="delete" />{t("delete")}</button>{/if}
    {#if can(rk, "update")}<button class="primary" onclick={() => navigate("/r/" + rk + "/" + id + "/edit")}><Icon name="edit" />{t("edit")}</button>{/if}
  </div>
  <section class="card">
    <div class="card-head"><h2>{t("details")}</h2></div>
    <div class="card-body">
      <dl class="detail-grid" style="margin: 0">
        {#each resource.fields as f}
          <div class="detail-item">
            <dt>{f.label}</dt>
            <dd>
              {#if editing === f.name}
                <input type={temporalControl(f, record.data[f.name]) === "datetime" ? "datetime-local" : temporalControl(f, record.data[f.name]) === "date" ? "date" : "text"} bind:value={draft} aria-label={f.label} onkeydown={(e) => { if (e.key === "Enter") saveInline(f.name); if (e.key === "Escape") editing = null; }} />
                <button class="sm primary" onclick={() => saveInline(f.name)}>{t("save")}</button>
                <button class="sm" onclick={() => (editing = null)}>{t("cancel")}</button>
              {:else}
                {#if f.column === "markdown" && record.data[f.name]}
                  <div class="markdown">{@html renderMarkdown(f.translatable ? localizedValue(record.data[f.name], app.locale) : String(record.data[f.name]))}</div>
                {:else if f.column === "gallery" && Array.isArray(record.data[f.name]) && record.data[f.name].length}
                  <div class="row" style="flex-wrap: wrap; gap: 8px">
                    {#each record.data[f.name] as d}
                      <button type="button" class="ghost" style="padding: 0; border-radius: 6px; overflow: hidden" onclick={() => (lightbox = d)}>
                        <img src={base + "/api/uploads/" + d} alt="" style="width: 64px; height: 64px; object-fit: cover; display: block" />
                      </button>
                    {/each}
                  </div>
                {:else if f.column === "repeater" && Array.isArray(record.data[f.name]) && record.data[f.name].length}
                  <ul style="margin: 0; padding-left: 18px">
                    {#each record.data[f.name] as item}
                      <li>{typeof item === "object" && item ? Object.entries(item).map(([k, val]) => k + ": " + String(val ?? "")).join(", ") : String(item)}</li>
                    {/each}
                  </ul>
                {:else}
                  <Cell row={record} field={f} {dataset} editable={can(rk, "update") && !f.readonly} ontoggle={async (v) => { draft = v; editing = f.name; await saveInline(f.name); }} />
                {/if}
                {#if can(rk, "update") && !f.readonly && !["toggle", "belongsTo", "manyToMany", "markdown", "gallery", "repeater"].includes(f.control) && !f.translatable}
                  <button class="icon ghost sm" aria-label={t("edit") + " " + f.label} onclick={() => { const original = record!.data[f.name]; draft = temporalControl(f, original) === "datetime" ? toLocalInput(original, app.timezone) : f.type === "money" && typeof original === "number" ? original / 100 : original ?? ""; editing = f.name; }}><Icon name="edit" small /></button>
                {/if}
              {/if}
            </dd>
          </div>
        {/each}
        <div class="detail-item"><dt>{t("createdAt")}</dt><dd>{formatDateTime(record.createdAt, app.locale)}</dd></div>
        <div class="detail-item"><dt>{t("updatedAt")}</dt><dd>{formatDateTime(record.updatedAt, app.locale)}</dd></div>
      </dl>
    </div>
  </section>
  {#each related as rel}
    <section class="card">
      <div class="card-head"><h2>{rel.resource.label}</h2><span class="badge">{rel.total}</span></div>
      <div class="table-wrap">
        <table class="data">
          <thead><tr>{#each rel.resource.fields.slice(0, 5) as f}<th>{f.label}</th>{/each}</tr></thead>
          <tbody>
            {#each rel.records as row}
              <tr>
                {#each rel.resource.fields.slice(0, 5) as f, i}
                  <td>{#if i === 0}<a href={href("/r/" + rel.resource.dataset + "/" + rel.resource.collection + "/" + row.id)}><strong>{relatedTitle(rel.resource, row, f.name)}</strong></a>{:else}<Cell {row} field={f} dataset={rel.resource.dataset} />{/if}</td>
                {/each}
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </section>
  {/each}
{/if}

<section class="card">
    <div class="card-head"><h2>{t("history")}</h2>{#if historyState === "ready"}<span class="badge">{history.length}</span>{/if}</div>
    {#if historyState === "loading"}
      <div class="card-body muted" aria-busy="true">{t("loading")}</div>
    {:else if historyState === "error"}
      <div class="card-body" role="alert">{t("historyError")} <button class="btn" type="button" onclick={() => historyTick++}>{t("retry")}</button></div>
    {:else if !history.length}
      <div class="card-body muted">{t("historyEmpty")}</div>
    {:else}
    <div class="table-wrap">
      <table class="data history">
        <tbody>
          {#each history as h}
            <tr>
              <td class="muted">{formatDateTime(h.at, app.locale)}</td><td>{h.actor}</td><td><span class="badge">{historyAction(h.action)}</span></td>
              <td class="muted history-diff">{historyDiff(h)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    {/if}
  </section>

{#if lightbox}
  <dialog open style="position: fixed; inset: 0; margin: auto; max-width: 90vw; max-height: 90vh; padding: 12px; border-radius: var(--radius-lg); border: 1px solid var(--border); background: var(--card); z-index: 60">
    <div class="row" style="justify-content: flex-end; margin-bottom: 8px"><button type="button" class="sm" onclick={() => (lightbox = null)}>{t("close")}</button></div>
    <img src={base + "/api/uploads/" + lightbox} alt="" style="max-width: 82vw; max-height: 76vh; display: block; border-radius: 6px" />
  </dialog>
{/if}

{#if activeAction}
  <dialog open style="position: fixed; inset: 0; margin: auto; max-width: 440px; width: 92vw; padding: 16px; border-radius: var(--radius-lg); border: 1px solid var(--border); background: var(--card); z-index: 60">
    <form onsubmit={(e) => { e.preventDefault(); runRowAction(activeAction!, actionInput); }}>
      <h2 style="margin-top: 0">{activeAction.label}</h2>
      <div class="stack" style="gap: 10px">
        {#each activeAction.fields ?? [] as af}
          <div class="field">
            <label for={"act-" + af.name}>{af.label}{#if af.required} *{/if}</label>
            {#if af.options?.length}
              <select id={"act-" + af.name} bind:value={actionInput[af.name]} required={af.required}>
                <option value="">{t("none")}</option>
                {#each af.options as o}<option value={o}>{o}</option>{/each}
              </select>
            {:else}
              <input id={"act-" + af.name} type={af.type === "number" ? "number" : "text"} bind:value={actionInput[af.name]} required={af.required} />
            {/if}
          </div>
        {/each}
      </div>
      <div class="row" style="justify-content: flex-end; gap: 8px; margin-top: 14px">
        <button type="button" onclick={() => (activeAction = null)}>{t("cancel")}</button>
        <button type="submit" class="primary" disabled={actionBusy}>{t("runAction")}</button>
      </div>
    </form>
  </dialog>
{/if}

<script lang="ts">
  import Icon from "../lib/Icon.svelte";
  import Cell from "./Cell.svelte";
  import Lightbox from "./Lightbox.svelte";
  import History from "./History.svelte";
  import Dialog from "./Dialog.svelte";
  import { temporalControl, toLocalInput, saveDateTime } from "../lib/temporal";
  import { api, base, localizedValue, ApiError, type Field, type Resource, type ResourceAction, type Row } from "../lib/api";
  import { app, t, toast, can, loadMeta, formatDateTime } from "../lib/state.svelte";
  import { localizeLabel } from "../lib/i18n";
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
  let lightboxField = $state("");
  let activeAction = $state<ResourceAction | null>(null);
  let actionInput = $state<Record<string, any>>({});
  let actionBusy = $state(false);
  function actionApplies(a: ResourceAction): boolean {
    if (a.inTrash) return false;
    if (a.scope !== "row" && !(a.scope === "bulk" && a.alsoRow)) return false;
    const data = record?.data ?? {};
    for (const [k, vs] of Object.entries(a.when ?? {})) if (!vs.includes(String(data[k] ?? ""))) return false;
    for (const [k, vs] of Object.entries(a.whenNot ?? {})) if (vs.includes(String(data[k] ?? ""))) return false;
    return true;
  }
  async function triggerRowAction(a: ResourceAction) {
    if (a.fields?.length) {
      const init: Record<string, any> = {};
      for (const af of a.fields) {
        if (a.fromRecord && record?.data[af.name] !== undefined) init[af.name] = record.data[af.name];
        else if (af.default !== undefined) init[af.name] = af.default;
      }
      activeAction = a;
      actionInput = init;
      return;
    }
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

  function relatedLabel(f: Field): string {
    if (f.name === "contactId") return app.locale === "ru" ? "Контакт" : "Contact";
    if (f.name === "dealId") return app.locale === "ru" ? "ID сделки" : localizeLabel(app.locale, f.label);
    if (f.name === "occurredAt" && app.locale === "ru") return "Время";
    return localizeLabel(app.locale, f.label);
  }
  const title = $derived(record && resource ? (record.data[resource.titleField + "__label"] ?? record.data[resource.titleField] ?? record.id) : "");
  function historyAction(a: string) {
    const k = "historyAction_" + a.replace(/\s+/g, "_");
    const tr = t(k as any);
    return tr === k ? a : tr;
  }
  function fieldLabel(k: string) {
    const f = resource?.fields.find((x) => x.name === k);
    return localizeLabel(app.locale, f?.label || k);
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
  <div class="crumbs"><a href={href("/r/" + rk)}>{localizeLabel(app.locale, resource.label)}</a><span>/</span><span>{title}</span></div>
  <div class="page-head">
    <h1>{title}</h1>
    {#each (resource.actions ?? []).filter(actionApplies) as a}
      <button class={a.tone === "danger" ? "danger" : a.tone === "primary" ? "primary" : ""} onclick={() => triggerRowAction(a)}>{a.label}</button>
    {/each}
    {#if can(rk, "delete")}<button class="danger" onclick={remove}><Icon name="delete" />{t("delete")}</button>{/if}
    {#if can(rk, "update")}<button class="primary" onclick={() => navigate("/r/" + rk + "/" + id + "/edit")}><Icon name="edit" />{t("edit")}</button>{/if}
  </div>
  <section class="card">
    <div class="card-head"><h2>{t("detailFields")}</h2></div>
    <div class="card-body">
      <dl class="detail-grid" style="margin: 0">
        {#each resource.fields as f}
          <div class="detail-item">
            <dt>{localizeLabel(app.locale, f.label)}</dt>
            <dd>
              {#if editing === f.name}
                <input type={temporalControl(f, record.data[f.name]) === "datetime" ? "datetime-local" : temporalControl(f, record.data[f.name]) === "date" ? "date" : "text"} bind:value={draft} aria-label={f.label} onkeydown={(e) => { if (e.key === "Enter") saveInline(f.name); if (e.key === "Escape") editing = null; }} />
                <button class="sm primary" onclick={() => saveInline(f.name)}>{t("save")}</button>
                <button class="sm" onclick={() => (editing = null)}>{t("cancel")}</button>
              {:else}
                {#if f.column === "markdown" && record.data[f.name]}
                  <div class="markdown">{@html (f.translatable ? localizedValue(record.data[f.name + "__html"], app.locale) : String(record.data[f.name + "__html"] ?? ""))}</div>
                {:else if f.column === "gallery" && Array.isArray(record.data[f.name]) && record.data[f.name].length}
                  <div class="row" style="flex-wrap: wrap; gap: 8px">
                    {#each record.data[f.name] as d}
                      <button type="button" class="ghost" style="padding: 0; border-radius: 6px; overflow: hidden" onclick={() => { lightboxField = f.name; lightbox = d; }}>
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
      <div class="card-head"><h2>{localizeLabel(app.locale, rel.resource.label)}</h2><span class="badge">{rel.total}</span></div>
      <div class="table-wrap">
        <table class="data">
          <thead><tr>{#each rel.resource.fields.slice(0, 5) as f}<th>{relatedLabel(f)}</th>{/each}</tr></thead>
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

<History entries={history} state={historyState} fields={resource?.fields ?? []} onretry={() => historyTick++} />

<Lightbox items={record && Array.isArray(record.data[lightboxField]) ? record.data[lightboxField] : []} current={lightbox} onclose={() => (lightbox = null)} />

{#if activeAction}
  <Dialog open label={activeAction.label} onclose={() => (activeAction = null)}>
    <form onsubmit={(e) => { e.preventDefault(); runRowAction(activeAction!, actionInput); }}>
      <h2 class="modal-title">{activeAction.label}</h2>
      <div class="stack" style="gap: 10px">
        {#each activeAction.fields ?? [] as af}
          <div class="field">
            <label for={"act-" + af.name}>{af.label}{#if af.required && !af.readonly} *{/if}</label>
            {#if af.options?.length}
              <select id={"act-" + af.name} bind:value={actionInput[af.name]} required={af.required && !af.readonly} disabled={af.readonly}>
                <option value="">{t("none")}</option>
                {#each af.options as o}<option value={o}>{o}</option>{/each}
              </select>
            {:else}
              <input id={"act-" + af.name} type={af.type === "number" ? "number" : "text"} bind:value={actionInput[af.name]} required={af.required && !af.readonly} disabled={af.readonly} />
            {/if}
          </div>
        {/each}
      </div>
      <div class="row" style="justify-content: flex-end; gap: 8px; margin-top: 14px">
        <button type="button" onclick={() => (activeAction = null)}>{t("cancel")}</button>
        <button type="submit" class="primary" disabled={actionBusy}>{t("runAction")}</button>
      </div>
    </form>
  </Dialog>
{/if}

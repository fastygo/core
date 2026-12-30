<script lang="ts">
  import Icon from "../lib/Icon.svelte";
  import Cell from "./Cell.svelte";
  import { temporalControl, toLocalInput, saveDateTime } from "../lib/temporal";
  import { api, ApiError, type Resource, type Row } from "../lib/api";
  import { app, t, toast, can, loadMeta } from "../lib/state.svelte";
  import { navigate, href } from "../lib/router.svelte";

  let { dataset, collection, id }: { dataset: string; collection: string; id: string } = $props();
  const rk = $derived(dataset + "/" + collection);
  let resource = $state<Resource | null>(null);
  let record = $state<Row | null>(null);
  let related = $state<{ resource: Resource; field: string; records: Row[]; total: number }[]>([]);
  let error = $state("");
  let editing = $state<string | null>(null);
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
      const value = field && temporalControl(field, original) === "datetime" ? saveDateTime(draft, original) : draft;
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
</script>

{#if error}
  <div class="card empty" role="alert">{error}</div>
{:else if resource && record}
  <div class="crumbs"><a href={href("/r/" + rk)}>{resource.label}</a><span>/</span><span>{title}</span></div>
  <div class="page-head">
    <h1>{title}</h1>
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
                <Cell row={record} field={f} {dataset} editable={can(rk, "update")} ontoggle={async (v) => { draft = v; editing = f.name; await saveInline(f.name); }} />
                {#if can(rk, "update") && !["toggle", "belongsTo", "manyToMany"].includes(f.control)}
                  <button class="icon ghost sm" aria-label={t("edit") + " " + f.label} onclick={() => { const original = record!.data[f.name]; draft = temporalControl(f, original) === "datetime" ? toLocalInput(original) : original ?? ""; editing = f.name; }}><Icon name="edit" small /></button>
                {/if}
              {/if}
            </dd>
          </div>
        {/each}
        <div class="detail-item"><dt>{t("createdAt")}</dt><dd>{new Date(record.createdAt).toLocaleString(app.locale)}</dd></div>
        <div class="detail-item"><dt>{t("updatedAt")}</dt><dd>{new Date(record.updatedAt).toLocaleString(app.locale)}</dd></div>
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

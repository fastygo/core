<script lang="ts">
  import Icon from "../lib/Icon.svelte";
  import Cell from "./Cell.svelte";
  import { localizeLabel, localizeValue } from "../lib/i18n";
  import Dialog from "./Dialog.svelte";
  import { listFilterFields } from "../lib/filters";
  import { api, ApiError, base, displayedTenantId, staleNoticeKey, download, key, type Field, type Resource, type ResourceAction, type Row } from "../lib/api";
  import { formatMoneyTotal } from "../lib/money";
  import { app, t, toast, can, loadMeta , formatDateTime } from "../lib/state.svelte";
  import { router, navigate, href } from "../lib/router.svelte";

  let { dataset, collection }: { dataset: string; collection: string } = $props();

  let resource = $state<Resource | null>(null);
  let rows = $state<Row[]>([]);
  let total = $state<number | null>(null);
  let nextCursor = $state("");
  let hasMore = $state(false);
  let prevCursors = $state<string[]>([]);
  let tabs = $state<{ value: string; label?: string; count?: number }[]>([]);
  let totals = $state<Record<string, number>>({});
  let currencyTotals = $state<Record<string, Record<string, number>>>({});
  function totalText(f: Field): string {
    const n = totals[f.name];
    if (n === undefined) return "";
    return f.column === "money" ? formatMoneyTotal(n, currencyTotals[f.name], f.type, app.locale) : n.toLocaleString(app.locale);
  }
  let trashCount = $state(0);
  let loading = $state(true);
  let error = $state("");
  let selected = $state<string[]>([]);
  let showFilters = $state(false);
  let showColumns = $state(false);
  let hidden = $state<string[]>([]);
  type SavedView = { id: string; name: string; query: string; shared: boolean };
  let views = $state<SavedView[]>([]);
  let importing = $state(false);
  let importOpen = $state(false);
  let importFile = $state<File | null>(null);
  let importAtomic = $state(false);
  let importPreview = $state<{ valid: number; failed: number; errors: any[] } | null>(null);
  let activeAction = $state<ResourceAction | null>(null);
  let activeActionMode = $state<"header" | "bulk">("header");
  let actionInput = $state<Record<string, any>>({});
  let actionBusy = $state(false);
  function initActionInput(a: ResourceAction) {
    const init: Record<string, any> = {};
    for (const af of a.fields ?? []) if (af.default !== undefined) init[af.name] = af.default;
    return init;
  }
  async function triggerHeaderAction(a: ResourceAction) {
    if (a.fields?.length) { activeActionMode = "header"; activeAction = a; actionInput = initActionInput(a); return; }
    if (a.confirm && !confirm(a.confirm)) return;
    await runAction(a, "header", {});
  }
  async function triggerBulkAction(a: ResourceAction) {
    if (!selected.length) return;
    if (a.fields?.length) { activeActionMode = "bulk"; activeAction = a; actionInput = initActionInput(a); return; }
    if (a.confirm && !confirm(a.confirm)) return;
    await runAction(a, "bulk", {});
  }
  async function runAction(a: ResourceAction, mode: "header" | "bulk", input: Record<string, any>) {
    actionBusy = true;
    try {
      const path = mode === "bulk" ? "/resources/" + rk + "/bulk-actions/" + encodeURIComponent(a.name) : "/resources/" + rk + "/actions/" + encodeURIComponent(a.name);
      const payload = mode === "bulk" ? { ids: selected, input } : { input };
      const out = await api(path, { method: "POST", json: payload });
      toast(out.message || t("saved"));
      activeAction = null;
      if (mode === "bulk") selected = [];
      await load();
    } catch (e) { toast(e instanceof Error ? e.message : String(e), true); } finally { actionBusy = false; }
  }

  const params = $derived(new URLSearchParams(router.search));
  const trash = $derived(params.get("trash") === "1");
  const rk = $derived(dataset + "/" + collection);
  const cursor = $derived(params.get("cursor") || "");
  const perPage = $derived(Number(params.get("limit") || params.get("perPage") || 24));
  // Page number shown as "Page N of M"; kept in the URL so a reload or shared link keeps it.
  const pageNo = $derived(Math.max(1, Number(params.get("page") || 1) || 1));
  const pageCount = $derived(total !== null ? Math.max(1, Math.ceil(total / Math.max(1, perPage))) : null);
  const sort = $derived(params.get("sort") || "");
    const visibleFields = $derived((resource?.fields ?? []).filter((f) => !hidden.includes(f.name)));

  function setParam(changes: Record<string, string | null>, resetCursor = true) {
    const p = new URLSearchParams(router.search);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "") p.delete(k);
      else p.set(k, v);
    }
    if (resetCursor) {
      p.delete("cursor");
      p.delete("page");
      prevCursors = [];
    }
    const s = p.toString();
    navigate("/r/" + rk + (s ? "?" + s : ""), true);
  }

  function goFirst() {
    prevCursors = [];
    setParam({ cursor: null, page: null }, false);
  }
  function goPrev() {
    if (prevCursors.length === 0) {
      goFirst();
      return;
    }
    const prev = prevCursors[prevCursors.length - 1];
    prevCursors = prevCursors.slice(0, -1);
    const prevPage = pageNo > 2 ? String(pageNo - 1) : null;
    setParam({ cursor: prev || null, page: prev ? prevPage : null }, false);
  }
  function goNext() {
    if (!nextCursor) return;
    prevCursors = [...prevCursors, cursor];
    setParam({ cursor: nextCursor, page: String(pageNo + 1) }, false);
  }

  let seq = 0;
  async function load() {
    const mine = ++seq;
    loading = true;
    error = "";
    try {
      const out = await api("/resources/" + rk + "/records?" + params.toString());
      if (mine !== seq) return;
      resource = out.resource;
      rows = out.records ?? [];
      total = typeof out.total === "number" ? out.total : null;
      nextCursor = out.nextCursor ?? "";
      hasMore = Boolean(out.hasMore);
      tabs = out.tabs ?? [];
      totals = out.totals ?? {};
      currencyTotals = out.currencyTotals ?? {};
      trashCount = out.trashCount ?? 0;
      selected = [];
    } catch (e) {
      error = e instanceof ApiError ? e.message : String(e);
    } finally {
      if (mine === seq) loading = false;
    }
  }
  async function loadViews() {
    try { views = (await api("/views?resource=" + encodeURIComponent(rk))).views ?? []; } catch { views = []; }
  }
  $effect(() => {
    router.search;
    dataset;
    collection;
    load();
  });
  $effect(() => {
    dataset;
    collection;
    loadViews();
  });

  function toggleSort(name: string) {
    setParam({ sort: sort === name ? "-" + name : sort === "-" + name ? name : name });
  }

  const filterFields = $derived(listFilterFields(resource?.fields ?? []).filter((f) => !f.pii || can(rk, "pii")));
  let optionCache = $state<Record<string, { id: string; label: string }[]>>({});
  async function optionsFor(target: string) {
    if (optionCache[target]) return;
    try { optionCache[target] = (await api("/resources/" + dataset + "/" + target + "/options")).options ?? []; } catch {}
  }

  const allChecked = $derived(rows.length > 0 && selected.length === rows.length);
  function toggleAll() {
    selected = allChecked ? [] : rows.map((r) => r.id);
  }

  async function bulk(action: string) {
    if (action === "delete" && !confirm(t("confirmDelete"))) return;
    if (action === "forceDelete" && !confirm(t("confirmForce"))) return;
    try {
      const out = await api("/resources/" + rk + "/bulk", { method: "POST", json: { action, ids: selected } });
      toast(action === "restore" ? t("restored") : t("deleted") + " (" + out.done + ")");
      await load();
      await loadMeta();
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), true);
    }
  }

  async function toggle(row: Row, field: string, value: boolean) {
    try {
      await api("/resources/" + rk + "/records/" + row.id, { method: "PATCH", json: { version: row.version, data: { [field]: value } } });
      await load();
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), true);
    }
  }

  async function exportCsv() {
    const p = new URLSearchParams(params);
    if (selected.length) p.set("ids", selected.join(","));
    if (hidden.length) p.set("columns", visibleFields.map((f) => f.name).join(","));
    await download("/resources/" + rk + "/export.csv?" + p.toString(), collection + ".csv");
  }

  async function exportXlsx() {
    const p = new URLSearchParams(params);
    if (selected.length) p.set("ids", selected.join(","));
    if (hidden.length) p.set("columns", visibleFields.map((f) => f.name).join(","));
    await download("/resources/" + rk + "/export.xlsx?" + p.toString(), collection + ".xlsx");
  }

  function importHeaders(): Record<string, string> {
    const h: Record<string, string> = {};
    if (app.me?.csrf) h["X-CSRF-Token"] = app.me.csrf;
    if (displayedTenantId()) h["X-Adminity-Tenant"] = displayedTenantId();
    return h;
  }

  async function runImport(dryRun: boolean) {
    if (!importFile) return;
    importing = true;
    try {
      const fd = new FormData();
      fd.append("file", importFile);
      if (dryRun) fd.append("dryRun", "1");
      if (importAtomic) fd.append("atomic", "1");
      const res = await fetch(base + "/api/resources/" + rk + "/import.csv", {
        method: "POST",
        credentials: "same-origin",
        headers: importHeaders(),
        body: fd,
      });
      const out = await res.json().catch(() => ({}));
      if (res.status === 409 && out?.error?.code === "tenant_changed") {
        try { sessionStorage.setItem(staleNoticeKey, "tenantChangedReload"); } catch {}
        window.location.reload();
        return;
      }
      if (!res.ok) throw new Error(out?.error?.message ?? res.statusText);
      if (dryRun) {
        importPreview = { valid: out.valid ?? 0, failed: out.failed ?? 0, errors: out.errors ?? [] };
        return;
      }
      toast(t("saved") + " (" + out.imported + (out.failed ? ", " + out.failed + " failed" : "") + ")");
      importOpen = false;
      importFile = null;
      importPreview = null;
      await load();
      await loadMeta();
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), true);
    } finally {
      importing = false;
    }
  }

  async function saveCurrentView() {
    const name = prompt(t("viewName"));
    if (!name?.trim()) return;
    try {
      await api("/views", { method: "POST", json: { resource: rk, name: name.trim(), query: params.toString(), shared: false } });
      toast(t("saved"));
      await loadViews();
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), true);
    }
  }

  async function deleteView(id: string) {
    try {
      await api("/views/" + id, { method: "DELETE" });
      await loadViews();
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), true);
    }
  }

  const activeFilters = $derived([...params.keys()].filter((k) => k.startsWith("filter.")).length);
</script>

{#if error}
  <div class="card empty" role="alert">{error}</div>
{:else if resource}
  <div class="crumbs"><a href={href("/")}>{t("dashboard")}</a><span>/</span><span>{resource.label}</span></div>
  <div class="page-head">
    <h1>{resource.label}{#if trash} · {t("trash")}{/if}</h1>
    {#each (resource?.actions ?? []).filter((a) => a.scope === "header") as a}
      <button class={a.tone === "danger" ? "danger" : a.tone === "primary" ? "primary" : ""} onclick={() => triggerHeaderAction(a)}>{a.label}</button>
    {/each}
    {#if can(rk, "export")}<button onclick={exportCsv}><Icon name="download" />{t("export")}</button><button onclick={exportXlsx}><Icon name="download" />{t("exportExcel")}</button>{/if}
    {#if can(rk, "create") && !resource?.readonly && !trash}
      <button disabled={importing} onclick={() => { importOpen = true; importPreview = null; }}><Icon name="file-up" />{t("importCsv")}</button>
    {/if}
    {#if trash}
      <button onclick={() => setParam({ trash: null })}><Icon name="chevron-left" />{t("back")}</button>
    {:else}
      <button onclick={() => setParam({ trash: "1" })}><Icon name="delete" />{t("trash")}{#if trashCount} ({trashCount}){/if}</button>
      {#if can(rk, "create") && !resource?.readonly}<button class="primary" onclick={() => navigate("/r/" + rk + "/new")}><Icon name="add" />{t("new")}</button>{/if}
    {/if}
  </div>

  <div class="card">
    {#if tabs.length && !trash}
      <div class="tabs" role="tablist">
        {#each tabs as tab}
          <button role="tab" aria-selected={(params.get("tab") || "") === tab.value} onclick={() => setParam({ tab: tab.value || null })}>
            {tab.label || (tab.value ? localizeValue(app.locale, tab.value) : t("all"))}{#if tab.count !== undefined}<span class="badge pill">{tab.count}</span>{/if}
          </button>
        {/each}
      </div>
    {/if}
    <div class="toolbar">
      <div class="search">
        <Icon name="search" />
        <input type="search" placeholder={t("search")} aria-label={t("search")} value={params.get("q") || ""} oninput={(e) => setParam({ q: e.currentTarget.value })} />
      </div>
      <button onclick={saveCurrentView}><Icon name="bookmark-plus" />{t("saveView")}</button>
      <button aria-expanded={showFilters} onclick={() => (showFilters = !showFilters)}><Icon name="list-checks" />{t("filters")}{#if activeFilters} ({activeFilters}){/if}</button>
      <div class="menu">
        <button aria-expanded={showColumns} onclick={() => (showColumns = !showColumns)}><Icon name="columns" />{t("columns")}</button>
        {#if showColumns}
          <div class="menu-list">
            {#each resource.fields as f}
              <label class="row" style="padding: 4px 12px; font-weight: 400"><input type="checkbox" checked={!hidden.includes(f.name)} onchange={() => (hidden = hidden.includes(f.name) ? hidden.filter((x) => x !== f.name) : [...hidden, f.name])} />{f.label}</label>
            {/each}
          </div>
        {/if}
      </div>
    </div>
    {#if views.length}
      <div class="row" style="padding: 4px 16px 8px; flex-wrap: wrap; gap: 8px">
        <span class="muted" style="font-size: 12px">{t("savedViews")}:</span>
        {#each views as v (v.id)}
          <span class="row" style="gap: 4px">
            <button class="sm" onclick={() => { prevCursors = []; navigate("/r/" + rk + (v.query ? "?" + v.query : ""), true); }}><Icon name="bookmark" small />{v.name}</button>
            <button class="icon ghost sm" aria-label={t("delete")} onclick={() => deleteView(v.id)}><Icon name="close" small /></button>
          </span>
        {/each}
      </div>
    {/if}
    {#if showFilters}
      <div class="filters">
        {#each filterFields as f}
          {#if f.control === "date" || f.control === "datetime" || f.name.endsWith("At")}
            <div class="field">
              <label for={"f-" + f.name}>{f.label}</label>
              <div class="row">
                <input id={"f-" + f.name} type="date" aria-label={f.label + " " + t("from")} value={params.get("filter." + f.name + ".from") || ""} onchange={(e) => setParam({ ["filter." + f.name + ".from"]: e.currentTarget.value })} />
                <input type="date" aria-label={f.label + " " + t("to")} value={params.get("filter." + f.name + ".to") || ""} onchange={(e) => setParam({ ["filter." + f.name + ".to"]: e.currentTarget.value })} />
              </div>
            </div>
          {:else if f.control === "belongsTo" && f.target}
            <div class="field">
              <label for={"f-" + f.name}>{f.label}</label>
              <select id={"f-" + f.name} value={params.get("filter." + f.name) || ""} onfocus={() => optionsFor(f.target!)} onchange={(e) => setParam({ ["filter." + f.name]: e.currentTarget.value })}>
                <option value="">{t("all")}</option>
                {#each optionCache[f.target] ?? [] as o}<option value={o.id}>{o.label}</option>{/each}
              </select>
            </div>
          {:else if f.filterChoices?.length}
            <div class="field">
              <label for={"f-" + f.name}>{f.label}</label>
              <select id={"f-" + f.name} value={params.get("filter." + f.name) || ""} onchange={(e) => setParam({ ["filter." + f.name]: e.currentTarget.value })}>
                <option value="">{t("all")}</option>
                {#each f.filterChoices as o}<option value={o}>{o}</option>{/each}
              </select>
            </div>
          {:else if f.control === "boolean"}
            <div class="field">
              <label for={"f-" + f.name}>{f.label}</label>
              <select id={"f-" + f.name} value={params.get("filter." + f.name) || ""} onchange={(e) => setParam({ ["filter." + f.name]: e.currentTarget.value })}>
                <option value="">{t("all")}</option><option value="true">{t("yes")}</option><option value="false">{t("no")}</option>
              </select>
            </div>
          {:else if f.control === "tags" || f.name === "tags"}
            <div class="field">
              <label for={"f-" + f.name}>{f.label}</label>
              <input id={"f-" + f.name} placeholder="tag1, tag2" value={params.get("filter." + f.name + ".hasAny") || ""} onchange={(e) => setParam({ ["filter." + f.name + ".hasAny"]: e.currentTarget.value })} />
            </div>
          {:else}
            <div class="field">
              <label for={"f-" + f.name}>{f.label}</label>
              <input id={"f-" + f.name} value={params.get("filter." + f.name + ".contains") || params.get("filter." + f.name) || ""} onchange={(e) => setParam({ ["filter." + f.name + ".contains"]: e.currentTarget.value, ["filter." + f.name]: null })} />
            </div>
          {/if}
        {/each}
        <div class="field" style="justify-content: flex-end"><button onclick={() => { const p: Record<string, null> = {}; for (const k of params.keys()) if (k.startsWith("filter.")) p[k] = null; setParam(p); }}>{t("clear")}</button></div>
      </div>
    {/if}

    {#if selected.length}
      <div class="bulkbar" role="toolbar" aria-label={t("actions")}>
        <strong>{selected.length} {t("selected")}</strong>
        {#if trash}
          {#if can(rk, "restore")}<button class="sm" onclick={() => bulk("restore")}><Icon name="history" small />{t("restore")}</button>{/if}
          {#if can(rk, "forceDelete")}<button class="sm danger" onclick={() => bulk("forceDelete")}><Icon name="delete" small />{t("deleteForever")}</button>{/if}
        {:else if can(rk, "delete")}
          <button class="sm danger" onclick={() => bulk("delete")}><Icon name="delete" small />{t("delete")}</button>
        {/if}
        {#each (resource?.actions ?? []).filter((a) => a.scope === "bulk" && !!a.inTrash === trash) as a}
          <button class={"sm" + (a.tone === "danger" ? " danger" : a.tone === "primary" ? " primary" : "")} onclick={() => triggerBulkAction(a)}>{a.label}</button>
        {/each}
      </div>
    {/if}

    <div class="table-wrap">
      <table class="data">
        <thead>
          <tr>
            <th class="check"><input type="checkbox" aria-label={t("all")} checked={allChecked} onchange={toggleAll} /></th>
            {#each visibleFields as f}
              <th class={{ num: ["number", "money"].includes(f.column) }} aria-sort={sort === f.name ? "ascending" : sort === "-" + f.name ? "descending" : "none"}>
                {#if f.sortable}<button onclick={() => toggleSort(f.name)}>{localizeLabel(app.locale, f.label)}{#if sort === f.name}<Icon name="sort-ascending" small />{:else if sort === "-" + f.name}<Icon name="chevron-down" small />{/if}</button>{:else}{localizeLabel(app.locale, f.label)}{/if}
              </th>
            {/each}
            {#if trash}<th>{t("deletedAt")}</th>{:else}<th><button onclick={() => toggleSort("updatedAt")}>{t("updatedAt")}</button></th>{/if}
          </tr>
        </thead>
        <tbody>
          {#each rows as row (row.id)}
            <tr>
              <td class="check"><input type="checkbox" aria-label={row.id} checked={selected.includes(row.id)} onchange={() => (selected = selected.includes(row.id) ? selected.filter((x) => x !== row.id) : [...selected, row.id])} /></td>
              {#each visibleFields as f}
                <td class={{ num: ["number", "money"].includes(f.column) || f.format === "money" }}>
                  {#if f.name === resource.titleField && !trash}
                    <a href={href("/r/" + rk + "/" + row.id)}><strong>{#if row.data[f.name + "__label"] ?? row.data[f.name]}{row.data[f.name + "__label"] ?? row.data[f.name]}{:else}<bdi dir="ltr" class="ltr">{row.id}</bdi>{/if}</strong></a>
                  {:else}
                    <Cell {row} field={f} {dataset} ontoggle={(v) => toggle(row, f.name, v)} editable={!trash && can(rk, "update")} />
                  {/if}
                </td>
              {/each}
              <td class="muted">{formatDateTime(trash ? row.deletedAt! : row.updatedAt, app.locale)}</td>
            </tr>
          {:else}
            <tr><td colspan={visibleFields.length + 2}><div class="empty"><Icon name="database" />{trash ? t("emptyTrash") : loading ? t("loading") : t("empty")}</div></td></tr>
          {/each}
        </tbody>
        {#if Object.keys(totals).length && rows.length}
          <tfoot>
            <tr>
              <td></td>
              {#each visibleFields as f}<td class={{ num: ["number", "money"].includes(f.column) || f.format === "money" }}>{totalText(f)}</td>{/each}
              <td></td>
            </tr>
          </tfoot>
        {/if}
      </table>
    </div>
    <div class="pager">
      <span class="muted" aria-live="polite">{total !== null ? total : rows.length} {t("records")}{#if total === null && hasMore}+{/if}</span>
      {#if pageCount !== null}<span class="muted pager-page">{t("page")} {pageNo} {t("of")} {pageCount}</span>{/if}
      <div class="spacer"></div>
      <label class="row">{t("perPage")}
        <select style="width: auto" value={String(perPage)} onchange={(e) => setParam({ limit: e.currentTarget.value, perPage: null })}>
          {#each [24, 48, 96] as n}<option value={String(n)}>{n}</option>{/each}
        </select>
      </label>
      <button class="sm" disabled={loading || (!cursor && prevCursors.length === 0)} onclick={goFirst}>{t("first")}</button>
      <button class="icon" aria-label={t("previous")} disabled={loading || (!cursor && prevCursors.length === 0)} onclick={goPrev}><Icon name="chevron-left" /></button>
      <button class="icon" aria-label={t("next")} disabled={loading || !hasMore} onclick={goNext}><Icon name="chevron-right" /></button>
    </div>
  </div>
{:else}
  <div class="skeleton"></div>
{/if}

{#if importOpen}
  <Dialog open label={t("importCsv")} onclose={() => (importOpen = false)}>
    <h2 class="modal-title">{t("importCsv")}</h2>
    <div class="stack" style="gap: 10px">
      <input type="file" accept=".csv,text/csv" onchange={(e) => { importFile = (e.currentTarget as HTMLInputElement).files?.[0] ?? null; importPreview = null; }} />
      <label class="row" style="gap: 6px"><input type="checkbox" bind:checked={importAtomic} /><span>{t("allOrNothing")}</span></label>
      {#if importPreview}
        <div class="muted" style="font-size: 13px">{importPreview.valid} OK, {importPreview.failed} failed</div>
        {#if importPreview.errors.length}
          <ul style="margin: 0; padding-left: 18px; max-height: 140px; overflow: auto; font-size: 12px">
            {#each importPreview.errors.slice(0, 10) as err}<li>Row {err.row}: {err.error || JSON.stringify(err.fields)}</li>{/each}
          </ul>
        {/if}
      {/if}
    </div>
    <div class="row" style="justify-content: flex-end; gap: 8px; margin-top: 14px">
      <button type="button" onclick={() => (importOpen = false)}>{t("cancel")}</button>
      <button type="button" disabled={importing || !importFile} onclick={() => runImport(true)}>{t("importValidate")}</button>
      <button type="button" class="primary" disabled={importing || !importFile} onclick={() => runImport(false)}>{t("importRun")}</button>
    </div>
  </Dialog>
{/if}

{#if activeAction}
  <Dialog open label={activeAction.label} onclose={() => (activeAction = null)}>
    <form onsubmit={(e) => { e.preventDefault(); runAction(activeAction!, activeActionMode, actionInput); }}>
      <h2 class="modal-title">{activeAction.label}</h2>
      <div class="stack" style="gap: 10px">
        {#each activeAction.fields ?? [] as af}
          <div class="field">
            <label for={"lact-" + af.name}>{af.label}{#if af.required && !af.readonly} *{/if}</label>
            {#if af.options?.length}
              <select id={"lact-" + af.name} bind:value={actionInput[af.name]} required={af.required && !af.readonly} disabled={af.readonly}>
                <option value="">{t("none")}</option>
                {#each af.options as o}<option value={o}>{o}</option>{/each}
              </select>
            {:else}
              <input id={"lact-" + af.name} type={af.type === "number" ? "number" : "text"} bind:value={actionInput[af.name]} required={af.required && !af.readonly} disabled={af.readonly} />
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

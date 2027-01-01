<script lang="ts">
  // Handwritten board for /r/<dataset>/<collection>-board: one column per choice of the
  // collection's "stage" field (or its tab field), mirroring the generated board screen.
  import { api, ApiError, type Field, type Resource, type Row } from "../lib/api";
  import { app, t, can } from "../lib/state.svelte";
  import { localizeLabel, localizeValue } from "../lib/i18n";
  import { router, navigate, href } from "../lib/router.svelte";
  import { formatMoney } from "../lib/money";
  import { fmtSpecValue } from "../lib/compose";
  import { kanbanBoard } from "../lib/kanban";

  let { dataset, collection }: { dataset: string; collection: string } = $props();

  let resource = $state<Resource | null>(null);
  let error = $state("");
  let columns = $state<{ stage: string; records: Row[]; total: number; totals: { currency: string; amount: number }[]; loading: boolean }[]>([]);
  let contactOptions = $state<{ id: string; label: string }[]>([]);
  let q = $state("");
  let filters = $state<Record<string, string>>({});

  const params = $derived(new URLSearchParams(router.search));
  const stageField = $derived<Field | undefined>(resource?.fields.find((f) => f.name === "stage") ?? resource?.fields.find((f) => f.name === resource?.tabField));
  const stages = $derived(stageField?.filterChoices ?? []);
  const filterFields = $derived((resource?.fields ?? []).filter((f) => f.name !== stageField?.name && (f.filterable || f.column === "belongsTo" || (f.format === "datetime" && f.name !== "updatedAt"))));
  const contactField = $derived(resource?.fields.find((f) => f.column === "belongsTo"));
  const amountField = $derived(resource?.fields.find((f) => f.column === "money" || f.format === "money"));
  const activityField = $derived(resource?.fields.find((f) => f.format === "datetime" && f.name !== "updatedAt"));
  const rk = $derived(dataset + "/" + collection);

  function query(stage: string): string {
    const p = new URLSearchParams();
    for (const [k, v] of params) if (k !== "gen") p.set(k, v);
    p.set("filter." + (stageField?.name ?? "stage"), stage);
    p.set("sort", activityField ? "-" + activityField.name : "-updatedAt");
    p.set("limit", "200");
    return p.toString();
  }

  let seq = 0;
  async function load() {
    const mine = ++seq;
    error = "";
    try {
      const head = await api("/resources/" + rk + "/records?limit=1");
      if (mine !== seq) return;
      resource = head.resource;
      const field = (head.resource.fields as Field[]).find((f) => f.name === "stage") ?? (head.resource.fields as Field[]).find((f) => f.name === head.resource.tabField);
      const list: string[] = field?.filterChoices ?? [];
      columns = list.map((stage) => ({ stage, records: [], total: 0, totals: [], loading: true }));
      const results = await Promise.all(list.map((stage) => api("/resources/" + rk + "/records?" + query(stage))));
      if (mine !== seq) return;
      columns = list.map((stage, i) => {
        const out = results[i];
        const money = (head.resource.fields as Field[]).find((f) => f.column === "money" || f.format === "money");
        const map = money ? out.currencyTotals?.[money.name] ?? {} : {};
        const totals = Object.keys(map).sort().map((currency) => ({ currency, amount: map[currency] }));
        return { stage, records: out.records ?? [], total: out.total ?? (out.records ?? []).length, totals, loading: false };
      });
    } catch (e) {
      if (mine !== seq) return;
      error = e instanceof ApiError ? e.message : String(e);
    }
  }

  $effect(() => {
    dataset;
    collection;
    router.search;
    load();
  });

  $effect(() => {
    const target = contactField?.target;
    if (!target) return;
    api("/resources/" + dataset + "/" + target + "/options").then((out) => { contactOptions = out.options ?? []; }).catch(() => { contactOptions = []; });
  });

  function setParams(changes: Record<string, string | null>) {
    const p = new URLSearchParams(router.search);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "") p.delete(k);
      else p.set(k, v);
    }
    const s = p.toString();
    navigate("/r/" + dataset + "/" + collection + "-board" + (s ? "?" + s : ""), true);
  }
  function applyFilters() {
    const changes: Record<string, string | null> = { q: q || null };
    for (const f of filterFields) {
      if (f.name === contactField?.name) { changes["filter." + f.name] = filters[f.name] || null; continue; }
      if (f.control === "date" || f.control === "datetime" || f.name.endsWith("At")) {
        changes["filter." + f.name + ".from"] = filters[f.name + ".from"] || null;
        changes["filter." + f.name + ".to"] = filters[f.name + ".to"] || null;
        continue;
      }
      changes["filter." + f.name] = filters[f.name] || null;
    }
    setParams(changes);
  }
  function clearFilters() {
    q = "";
    filters = {};
    navigate("/r/" + dataset + "/" + collection + "-board", true);
  }
  $effect(() => {
    q = params.get("q") ?? "";
    const next: Record<string, string> = {};
    for (const [k, v] of params) if (k.startsWith("filter.")) next[k.slice(7)] = v;
    filters = next;
  });

  function money(row: Row): string {
    const f = amountField;
    if (!f) return "";
    const v = row.data[f.name];
    if (typeof v !== "number") return fmtSpecValue(v);
    return formatMoney(f.type === "money" ? v / 100 : v, row.data[f.currencyField || "currency"], app.locale);
  }
  function totalMoney(c: { currency: string; amount: number }): string {
    const f = amountField;
    return formatMoney(f?.type === "money" ? c.amount / 100 : c.amount, c.currency, app.locale);
  }
  function stageLabel(stage: string): string {
    const v = localizeValue(app.locale, stage);
    return app.locale === "en" && v === stage ? stage.charAt(0).toUpperCase() + stage.slice(1) : v;
  }
  const boardTitle = $derived(resource ? t("pipelineBoard") : "");
</script>

{#if error}
  <div class="card empty" role="alert">{error}</div>
{:else if resource}
  <section class="spec-screen">
    <header class="row">
      <div class="row">
        <h1>{boardTitle}</h1>
      </div>
      <div class="row">
        <button type="button" onclick={() => navigate("/r/" + rk)}>{localizeLabel(app.locale, resource.label)}</button>
        {#if can(rk, "create") && !resource.readonly}<button type="button" class="primary" onclick={() => navigate("/r/" + rk + "/new")}>{t("new")}</button>{/if}
      </div>
    </header>
    <div class="row" role="search" aria-label={t("search")}>
      <input type="text" id="f-q" placeholder={t("search")} bind:value={q} onkeydown={(e) => { if (e.key === "Enter") { e.preventDefault(); applyFilters(); } }} />
    </div>
    <div class="card card-body" role="group" aria-label={t("filters")}>
      <form class="row" style="gap: 12px; align-items: flex-end; flex-wrap: wrap" onsubmit={(e) => { e.preventDefault(); applyFilters(); }}>
        {#each filterFields as f (f.name)}
          <div class="field">
            <label class="spec-label" for={"f-" + f.name}>{localizeLabel(app.locale, f.label)}</label>
            {#if f.name === contactField?.name}
              <select id={"f-" + f.name} value={filters[f.name] ?? ""} onchange={(e) => { filters[f.name] = e.currentTarget.value; applyFilters(); }}>
                <option value="">{t("all")}</option>
                {#each contactOptions as opt}<option value={opt.id}>{opt.label}</option>{/each}
              </select>
            {:else if f.control === "date" || f.control === "datetime" || f.name.endsWith("At")}
              <div class="row">
                <input type="date" id={"f-" + f.name + ".from"} value={filters[f.name + ".from"] ?? ""} onchange={(e) => { filters[f.name + ".from"] = e.currentTarget.value; applyFilters(); }} />
                <input type="date" id={"f-" + f.name + ".to"} value={filters[f.name + ".to"] ?? ""} onchange={(e) => { filters[f.name + ".to"] = e.currentTarget.value; applyFilters(); }} />
              </div>
            {:else}
              <input type="text" id={"f-" + f.name} placeholder={localizeLabel(app.locale, f.label)} value={filters[f.name] ?? ""} oninput={(e) => { filters[f.name] = e.currentTarget.value; }} onchange={() => applyFilters()} />
            {/if}
          </div>
        {/each}
        <button type="button" class="ghost" onclick={clearFilters}>{t("boardClear")}</button>
      </form>
    </div>
    <div class="spec-kanban-board" style="gap: 16px" {@attach (node) => { const r = kanbanBoard(node, { dataset, onmoved: () => load() }); return () => r?.destroy?.(); }}>
      {#each columns as col (col.stage)}
        <section class="card spec-kanban-column" data-stage={col.stage}>
          <div class="card-body stack" style="gap: 8px">
            <h2>{stageLabel(col.stage)}</h2>
            <span class="badge">{col.total}</span>
            <div class="row">
              {#each col.totals as total (total.currency)}
                <span class="spec-align-end spec-tabular money">{totalMoney(total)}</span>
              {/each}
            </div>
            {#if col.loading}
              <div class="skeleton skeleton-block" aria-hidden="true" aria-busy="true"></div>
            {/if}
            {#each col.records as row (row.id)}
              <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
              <article class="card spec-kanban-card" role="group" tabindex="0" draggable="true" data-record-id={row.id}>
                <a href={href("/r/" + rk + "/" + row.id)} class="spec-truncate">{fmtSpecValue(row.data[resource.titleField])}</a>
                {#if amountField}<span class="spec-align-end spec-tabular money">{money(row)}</span>{/if}
                {#if contactField && row.data[contactField.name]}
                  <a href={href("/r/" + dataset + "/" + contactField.target + "/" + row.data[contactField.name])} class="spec-truncate">{fmtSpecValue(row.data[contactField.name + "__label"])}</a>
                {/if}
                {#if activityField}<span>{fmtSpecValue(row.data[activityField.name], "datetime")}</span>{/if}
              </article>
            {/each}
            {#if !col.loading && col.total === 0}
              <span>{t("emptyStage")}</span>
            {/if}
          </div>
        </section>
      {/each}
    </div>
  </section>
{/if}

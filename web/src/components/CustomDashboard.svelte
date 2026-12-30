<script lang="ts">
  import { api } from "../lib/api";
  import { app, t, toast } from "../lib/state.svelte";
  import { navigate } from "../lib/router.svelte";
  import { formatMoney } from "../lib/money";

  let { id }: { id: string } = $props();
  let dash = $state<any>(null);
  let catalog = $state<any[]>([]);
  let editing = $state(false);
  let formTitle = $state("");
  let formShared = $state(false);
  let formWidgets = $state<Record<string, boolean>>({});
  let saving = $state(false);
  let data = $state<Record<string, any>>({});
  let status = $state<Record<string, "loading" | "ready" | "error">>({});
  let widgetError = $state<Record<string, string>>({});
  let error = $state("");
  let loading = $state(true);
  let tick = $state(0);

  async function loadWidget(did: string, wid: string) {
    status = { ...status, [wid]: "loading" };
    try {
      const out = await api("/dashboards/" + did + "/widgets/" + wid);
      data = { ...data, [wid]: out };
      status = { ...status, [wid]: "ready" };
    } catch (e) {
      widgetError = { ...widgetError, [wid]: e instanceof Error ? e.message : String(e) };
      status = { ...status, [wid]: "error" };
    }
  }

  $effect(() => {
    const did = id;
    tick;
    (async () => {
      error = "";
      loading = true;
      try {
        const out = await api("/dashboards");
        catalog = out.catalog ?? [];
        dash = did === "new" ? null : (out.dashboards ?? []).find((d: any) => d.id === did) ?? null;
        editing = did === "new";
        formTitle = dash?.title ?? "";
        formShared = !!dash?.shared;
        const sel: Record<string, boolean> = {};
        for (const k of dash?.widgetKeys ?? []) sel[k] = true;
        formWidgets = sel;
        data = {};
        status = {};
        widgetError = {};
        await Promise.allSettled((dash?.widgets ?? []).map((w: any) => loadWidget(did, w.id)));
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      } finally {
        loading = false;
      }
    })();
  });
  const max = (buckets: any[]) => Math.max(1, ...buckets.map((b) => Math.abs(b.value)));

  function fieldOf(wid: string, name: string | undefined) {
    if (!name) return null;
    return (data[wid]?.fields ?? []).find((f: any) => f.name === name) ?? null;
  }
  function isMoney(f: any) {
    return !!f && (f.type === "money" || f.format === "money" || f.column === "money");
  }
  function moneyText(wid: string, n: number, currency: unknown) {
    const f = fieldOf(wid, data[wid]?.widget?.query?.field);
    const amount = f?.type === "money" ? n / 100 : n;
    return formatMoney(amount, currency, app.locale);
  }
  function statText(w: any) {
    const res = data[w.id]?.result;
    const f = fieldOf(w.id, w.query?.field);
    if (!isMoney(f)) return (res?.value ?? 0).toLocaleString(app.locale);
    const buckets = res?.buckets ?? [];
    if (w.query?.groupBy && buckets.length) {
      return buckets.map((b: any) => moneyText(w.id, b.value, b.key)).join(" + ");
    }
    return moneyText(w.id, res?.value ?? 0, undefined);
  }
  function bucketText(w: any, b: any) {
    const f = fieldOf(w.id, w.query?.field);
    if (isMoney(f) && w.query?.groupBy && fieldOf(w.id, w.query.groupBy) && w.query.groupBy === (f.currencyField || "currency")) {
      return moneyText(w.id, b.value, b.key);
    }
    if (isMoney(f)) return moneyText(w.id, b.value, undefined);
    return b.value.toLocaleString(app.locale);
  }
  function cellText(wid: string, row: any, c: string) {
    const f = fieldOf(wid, c);
    const v = row.data?.[c];
    if (v == null) return "";
    if (isMoney(f) && typeof v === "number") {
      const amount = f.type === "money" ? v / 100 : v;
      return formatMoney(amount, row.data?.[f.currencyField || "currency"], app.locale);
    }
    return String(v);
  }
  function cellMoney(wid: string, c: string) {
    return isMoney(fieldOf(wid, c));
  }
  function isEmpty(w: any) {
    const d = data[w.id];
    if (!d) return true;
    if (w.type === "table") return !(d.rows ?? []).length;
    if (w.type === "stat") return (d.result?.count ?? 0) === 0;
    return !(d.result?.buckets ?? []).length;
  }
  async function saveDash(e: SubmitEvent) {
    e.preventDefault();
    saving = true;
    try {
      const widgets = Object.keys(formWidgets).filter((k) => formWidgets[k]);
      if (id === "new") {
        const out = await api("/dashboards", { method: "POST", json: { title: formTitle, shared: formShared, widgets } });
        toast(t("saved"));
        navigate("/d/" + out.dashboard.id);
      } else {
        await api("/dashboards/" + encodeURIComponent(id), { method: "PATCH", json: { title: formTitle, shared: formShared, widgets } });
        editing = false;
        tick++;
        toast(t("saved"));
      }
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), true);
    } finally {
      saving = false;
    }
  }
  async function deleteDash() {
    if (!confirm(t("deleteConfirm"))) return;
    try {
      await api("/dashboards/" + encodeURIComponent(id), { method: "DELETE" });
      toast(t("deleted"));
      navigate("/");
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), true);
    }
  }
</script>

<div class="page-head">
  <h1>{id === "new" ? t("newDashboard") : (dash?.titles?.[app.locale] ?? dash?.title ?? id)}</h1>
  {#if dash && dash.canEdit && !editing}
    <div class="row">
      <button class="sm" type="button" onclick={() => (editing = true)}>{t("edit")}</button>
      <button class="sm danger" type="button" onclick={deleteDash}>{t("delete")}</button>
    </div>
  {/if}
</div>
{#if editing}
  <form class="card" onsubmit={saveDash}>
    <div class="card-body stack">
      <div class="field"><label for="ud-title">{t("dashboardTitle")}</label><input id="ud-title" bind:value={formTitle} required /></div>
      <label class="row" style="gap: 8px"><input type="checkbox" bind:checked={formShared} /><span>{t("sharedDashboard")}</span></label>
      <div class="stack" style="gap: 4px">
        <span class="muted">{t("widgets")}</span>
        {#each catalog as w}
          <label class="row" style="gap: 8px"><input type="checkbox" bind:checked={formWidgets[w.key]} /><span>{w.titles?.[app.locale] ?? w.title} <span class="muted">({w.type})</span></span></label>
        {/each}
      </div>
    </div>
    <div class="card-foot">
      {#if id !== "new"}<button type="button" onclick={() => (editing = false)}>{t("cancel")}</button>{/if}
      <div class="spacer"></div>
      <button class="primary" type="submit" disabled={saving}>{t("save")}</button>
    </div>
  </form>
{/if}
{#if error}<div class="card empty" role="alert">{error} <button class="btn" type="button" onclick={() => tick++}>{t("retry")}</button></div>{/if}
{#if !loading && !error && dash && !(dash.widgets ?? []).length}<div class="card empty">{t("empty")}</div>{/if}
<div class="stats">
  {#each (dash?.widgets ?? []).filter((w: any) => w.type === "stat") as w}
    <div class="card stat">
      <span class="muted">{w.titles?.[app.locale] ?? w.title}</span>
      {#if status[w.id] === "error"}
        <span role="alert">{widgetError[w.id]}</span>
        <button class="btn" type="button" onclick={() => loadWidget(id, w.id)}>{t("retry")}</button>
      {:else if status[w.id] !== "ready"}
        <span class="muted" aria-busy="true">{t("loading")}</span>
      {:else if isEmpty(w)}
        <span class="muted">{t("empty")}</span>
      {:else}
        <span class="value" class:money={isMoney(fieldOf(w.id, w.query?.field))} style={isMoney(fieldOf(w.id, w.query?.field)) ? "text-align: right" : ""}>{statText(w)}</span>
      {/if}
    </div>
  {/each}
</div>
<div class="charts">
  {#each (dash?.widgets ?? []).filter((w: any) => w.type !== "stat") as w}
    <section class="card">
      <div class="card-head"><h2>{w.titles?.[app.locale] ?? w.title}</h2></div>
      {#if status[w.id] === "error"}
        <div class="card-body" role="alert">{widgetError[w.id]} <button class="btn" type="button" onclick={() => loadWidget(id, w.id)}>{t("retry")}</button></div>
      {:else if status[w.id] !== "ready"}
        <div class="card-body muted" aria-busy="true">{t("loading")}</div>
      {:else if isEmpty(w)}
        <div class="card-body muted">{t("empty")}</div>
      {:else if w.type === "table"}
        <div class="table-wrap">
          <table class="data">
            <tbody>
              {#each data[w.id]?.rows ?? [] as row}
                <tr>{#each w.columns ?? [] as c}<td class:num={cellMoney(w.id, c)}>{#if cellMoney(w.id, c)}<span class="money">{cellText(w.id, row, c)}</span>{:else}{cellText(w.id, row, c)}{/if}</td>{/each}</tr>
              {/each}
            </tbody>
          </table>
        </div>
      {:else}
        <div class="card-body stack" style="gap: 8px">
          {#each data[w.id]?.result?.buckets ?? [] as b}
            <div>
              <div class="row"><span>{b.key}</span><span class="muted" class:money={isMoney(fieldOf(w.id, w.query?.field))} style="margin-inline-start: auto">{bucketText(w, b)}</span></div>
              <div style="height: 8px; background: var(--muted); border-radius: 4px"><div style={"height: 8px; border-radius: 4px; background: var(--chart-2); width: " + (Math.abs(b.value) * 100) / max(data[w.id]?.result?.buckets ?? []) + "%"}></div></div>
            </div>
          {/each}
        </div>
      {/if}
    </section>
  {/each}
</div>

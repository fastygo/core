<script lang="ts">
  import { api } from "../lib/api";
  import { app, t } from "../lib/state.svelte";
  import { formatMoney } from "../lib/money";

  let { id }: { id: string } = $props();
  let dash = $state<any>(null);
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
        dash = (out.dashboards ?? []).find((d: any) => d.id === did) ?? null;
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
</script>

<div class="page-head"><h1>{dash?.title ?? id}</h1></div>
{#if error}<div class="card empty" role="alert">{error} <button class="btn" type="button" onclick={() => tick++}>{t("retry")}</button></div>{/if}
{#if !loading && !error && dash && !(dash.widgets ?? []).length}<div class="card empty">{t("empty")}</div>{/if}
<div class="stats">
  {#each (dash?.widgets ?? []).filter((w: any) => w.type === "stat") as w}
    <div class="card stat">
      <span class="muted">{w.title}</span>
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
      <div class="card-head"><h2>{w.title}</h2></div>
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
              <div class="row"><span>{b.key}</span><span class="muted" class:money={isMoney(fieldOf(w.id, w.query?.field))} style="margin-left: auto">{bucketText(w, b)}</span></div>
              <div style="height: 8px; background: var(--muted); border-radius: 4px"><div style={"height: 8px; border-radius: 4px; background: var(--chart-2); width: " + (Math.abs(b.value) * 100) / max(data[w.id]?.result?.buckets ?? []) + "%"}></div></div>
            </div>
          {/each}
        </div>
      {/if}
    </section>
  {/each}
</div>

<script lang="ts">
  import { api } from "../lib/api";
  import { app, t, toast } from "../lib/state.svelte";

  let { slug }: { slug: string } = $props();
  let page = $state<any>(null);
  let widgets = $state<Record<string, any>>({});
  let status = $state<Record<string, "loading" | "ready" | "error">>({});
  let widgetError = $state<Record<string, string>>({});
  let values = $state<Record<string, string>>({});
  let submitting = $state(false);
  let loading = $state(true);
  let error = $state("");

  async function loadWidget(s: string, wid: string) {
    status = { ...status, [wid]: "loading" };
    try {
      const out = await api("/pages/" + encodeURIComponent(s) + "/widgets/" + encodeURIComponent(wid));
      widgets = { ...widgets, [wid]: out };
      status = { ...status, [wid]: "ready" };
    } catch (e) {
      widgetError = { ...widgetError, [wid]: e instanceof Error ? e.message : String(e) };
      status = { ...status, [wid]: "error" };
    }
  }

  $effect(() => {
    const s = slug;
    (async () => {
      loading = true;
      error = "";
      try {
        page = await api("/pages/" + encodeURIComponent(s));
        values = {};
        widgets = {};
        status = {};
        widgetError = {};
        await Promise.allSettled((page?.widgets ?? []).map((w: any) => loadWidget(s, w.id)));
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      } finally {
        loading = false;
      }
    })();
  });

  async function submitForm(e: SubmitEvent) {
    e.preventDefault();
    submitting = true;
    try {
      const out = await api("/pages/" + encodeURIComponent(slug) + "/submit", { method: "POST", json: { values } });
      toast(out.message || t("saved"));
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), true);
    } finally {
      submitting = false;
    }
  }
</script>

<div class="page-head"><h1>{page?.title ?? slug}</h1></div>
{#if loading}<div class="skeleton"></div>{/if}
{#if error}<div class="card empty" role="alert">{error}</div>{/if}
{#if page?.html}
  <section class="card"><div class="card-body">{@html page.html}</div></section>
{/if}
{#if page?.widgets?.length}
  <div class="stats">
    {#each page.widgets as w}
      <div class="card stat">
        <span class="muted">{w.title}</span>
        {#if status[w.id] === "error"}
          <span role="alert">{widgetError[w.id]}</span>
          <button class="btn" type="button" onclick={() => loadWidget(slug, w.id)}>{t("retry")}</button>
        {:else if status[w.id] !== "ready"}
          <span class="muted" aria-busy="true">{t("loading")}</span>
        {:else}
          <span class="value">{(widgets[w.id]?.result?.value ?? 0).toLocaleString(app.locale)}</span>
        {/if}
      </div>
    {/each}
  </div>
{/if}
{#if page?.table}
  <section class="card"><div class="table-wrap"><table class="data">
    <thead><tr>{#each page.table.columns ?? [] as c}<th>{c}</th>{/each}</tr></thead>
    <tbody>
      {#each page.table.rows ?? [] as row}
        <tr>{#each row as cell}<td>{cell}</td>{/each}</tr>
      {:else}<tr><td colspan={(page.table.columns ?? []).length || 1} class="empty">{t("empty")}</td></tr>{/each}
    </tbody>
  </table></div></section>
{/if}
{#if page?.form}
  <form class="card" onsubmit={submitForm}>
    <div class="card-body form-grid">
      {#each page.form.fields ?? [] as f}
        <div class="field">
          <label for={"pf-" + f.name}>{f.label}</label>
          {#if f.type === "textarea"}
            <textarea id={"pf-" + f.name} bind:value={values[f.name]} required={f.required} placeholder={f.placeholder}></textarea>
          {:else if f.options?.length}
            <select id={"pf-" + f.name} bind:value={values[f.name]} required={f.required}>
              <option value="">—</option>
              {#each f.options as opt}<option value={opt}>{opt}</option>{/each}
            </select>
          {:else}
            <input id={"pf-" + f.name} type={f.type || "text"} bind:value={values[f.name]} required={f.required} placeholder={f.placeholder} />
          {/if}
        </div>
      {/each}
    </div>
    <div class="card-foot"><div class="spacer"></div><button class="primary" type="submit" disabled={submitting}>{page.form.submitLabel || t("save")}</button></div>
  </form>
{/if}

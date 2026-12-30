<script lang="ts">
  import Icon from "../lib/Icon.svelte";
  import Combobox from "./Combobox.svelte";
  import { api, base, ApiError, type Field, type Resource, type Row } from "../lib/api";
  import { temporalControl, toLocalInput, saveDateTime } from "../lib/temporal";
  import { app } from "../lib/state.svelte";
  import { t, toast } from "../lib/state.svelte";
  import { navigate, href } from "../lib/router.svelte";

  let { dataset, collection, id = "" }: { dataset: string; collection: string; id?: string } = $props();
  const rk = $derived(dataset + "/" + collection);
  const editing = $derived(id !== "");

  let resource = $state<Resource | null>(null);
  let record = $state<Row | null>(null);
  let values = $state<Record<string, any>>({});
  let errors = $state<Record<string, string>>({});
  let message = $state("");
  let busy = $state(false);
  let dirty = $state(false);
  let options = $state<Record<string, { id: string; label: string }[]>>({});

  function initial(f: Field, v: any) {
    if (f.control === "toggle") return v === true;
    // Money is stored in minor units and displayed divided by 100; edit it in major units too.
    if (f.type === "money" && typeof v === "number") return v / 100;
    if (f.control === "manyToMany") return Array.isArray(v) ? v : [];
    if (f.control === "json") return v === undefined || v === null ? "" : JSON.stringify(v, null, 2);
    const temporal = temporalControl(f, v);
    if (temporal === "datetime" && typeof v === "string") return toLocalInput(v, app.timezone);
    if (v === null || v === undefined) return "";
    return v;
  }

  const tc = (f: Field) => temporalControl(f, record?.data[f.name]);

  $effect(() => {
    const d = dataset, c = collection, rid = id;
    (async () => {
      message = "";
      if (rid) {
        const out = await api("/resources/" + d + "/" + c + "/records/" + rid);
        resource = out.resource;
        record = out.record;
      } else {
        const out = await api("/resources/" + d + "/" + c + "/records?perPage=1");
        resource = out.resource;
        record = null;
      }
      const vals: Record<string, any> = {};
      for (const f of resource!.fields) vals[f.name] = initial(f, record?.data[f.name]);
      values = vals;
      dirty = false;
      for (const f of resource!.fields) {
        if (f.target && !options[f.target]) {
          try { options[f.target] = (await api("/resources/" + d + "/" + f.target + "/options")).options ?? []; } catch { options[f.target] = []; }
        }
      }
    })().catch((e) => (message = e.message));
  });

  function changed() { dirty = true; }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    errors = {};
    message = "";
    const data: Record<string, any> = {};
    for (const f of resource!.fields) {
      if (f.readonly) continue;
      let v = values[f.name];
      if (tc(f) === "datetime") v = saveDateTime(v, record?.data[f.name], app.timezone);
      if (f.control === "number" || f.control === "money" || f.control === "decimal") v = v === "" ? null : Number(String(v).replace(",", "."));
      if (f.type === "money" && typeof v === "number") v = Math.round(v * 100);
      data[f.name] = v;
    }
    try {
      if (editing) {
        await api("/resources/" + rk + "/records/" + id, { method: "PATCH", json: { version: record!.version, data } });
        dirty = false;
        toast(t("saved"));
        navigate("/r/" + rk + "/" + id);
      } else {
        const out = await api("/resources/" + rk + "/records", { method: "POST", json: { data } });
        dirty = false;
        toast(t("saved"));
        navigate("/r/" + rk + "/" + out.id);
      }
    } catch (err) {
      if (err instanceof ApiError) {
        errors = err.fields;
        message = err.status === 409 ? t("conflict") : err.message;
      } else message = String(err);
    } finally {
      busy = false;
    }
  }

  function beforeUnload(e: BeforeUnloadEvent) {
    if (dirty) e.preventDefault();
  }
  const full = (f: Field) => ["textarea", "json", "manyToMany"].includes(f.control);
  function wrapRich(name: string, openTag: string, closeTag: string) {
    const cur = String(values[name] ?? "");
    const el = document.getElementById("in-" + name) as HTMLTextAreaElement | null;
    const start = el?.selectionStart ?? cur.length;
    const end = el?.selectionEnd ?? cur.length;
    if (el && end > start) {
      // Wrap the selected text and keep it selected.
      values[name] = cur.slice(0, start) + openTag + cur.slice(start, end) + closeTag + cur.slice(end);
      changed();
      queueMicrotask(() => {
        el.focus();
        el.setSelectionRange(start + openTag.length, end + openTag.length);
      });
      return;
    }
    values[name] = cur + (cur ? "\n" : "") + openTag + "text" + closeTag;
    changed();
  }
  async function uploadMedia(name: string, file: File | undefined) {
    if (!file) return;
    const fd = new FormData();
    fd.append("file", file);
    try {
      const out = await api("/uploads", { method: "POST", body: fd });
      values[name] = out.digest;
      changed();
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), true);
    }
  }
  const searchTimers: Record<string, ReturnType<typeof setTimeout>> = {};
  function searchOptions(target: string, q: string) {
    clearTimeout(searchTimers[target]);
    searchTimers[target] = setTimeout(async () => {
      try {
        const found: { id: string; label: string }[] = (await api("/resources/" + dataset + "/" + target + "/options?q=" + encodeURIComponent(q))).options ?? [];
        const known = options[target] ?? [];
        const ids = new Set(known.map((o) => o.id));
        options[target] = [...known, ...found.filter((o) => !ids.has(o.id))];
      } catch {}
    }, 150);
  }
  const errText = (code: string) => (code === "required" ? t("required") : code);
</script>

<svelte:window onbeforeunload={beforeUnload} />

{#if resource}
  <div class="crumbs"><a href={href("/r/" + rk)}>{resource.label}</a><span>/</span><span>{editing ? t("edit") : t("new")}</span></div>
  <div class="page-head"><h1>{editing ? t("edit") : t("new")} · {resource.singular}</h1></div>
  <form class="card" onsubmit={submit} novalidate>
    <div class="card-body form-grid">
      {#each resource.fields as f (f.name)}
        <fieldset class={["field", { full: full(f) }]} disabled={f.readonly} style="border:0;margin:0;padding:0;min-width:0">
          {#if f.control !== "toggle"}<label for={"in-" + f.name}>{f.label}{#if f.required} *{/if}</label>{/if}
          {#if f.control === "textarea"}
            {#if !f.readonly}
              <div class="row" style="gap: 4px">
                <button type="button" class="icon ghost sm" aria-label="Bold" onmousedown={(e) => e.preventDefault()} onclick={() => wrapRich(f.name, "<strong>", "</strong>")}><Icon name="bold" small /></button>
                <button type="button" class="icon ghost sm" aria-label="Italic" onmousedown={(e) => e.preventDefault()} onclick={() => wrapRich(f.name, "<em>", "</em>")}><Icon name="italic" small /></button>
                <button type="button" class="icon ghost sm" aria-label="Heading" onmousedown={(e) => e.preventDefault()} onclick={() => wrapRich(f.name, "<h3>", "</h3>")}><Icon name="heading" small /></button>
                <button type="button" class="icon ghost sm" aria-label="List" onmousedown={(e) => e.preventDefault()} onclick={() => wrapRich(f.name, "<ul><li>", "</li></ul>")}><Icon name="list" small /></button>
                <button type="button" class="icon ghost sm" aria-label="Link" onmousedown={(e) => e.preventDefault()} onclick={() => wrapRich(f.name, '<a href="https://">', "</a>")}><Icon name="link" small /></button>
              </div>
            {/if}
            <textarea id={"in-" + f.name} bind:value={values[f.name]} oninput={changed} aria-invalid={errors[f.name] ? "true" : undefined}></textarea>
          {:else if f.control === "media"}
            <div class="row">
              {#if values[f.name]}<a href={base + "/api/uploads/" + values[f.name]} target="_blank" rel="noopener">{String(values[f.name]).slice(0, 12)}</a><button type="button" class="sm" onclick={() => { values[f.name] = ""; changed(); }}>{t("clear")}</button>{/if}
              <input id={"in-" + f.name} type="file" onchange={(e) => uploadMedia(f.name, e.currentTarget.files?.[0])} aria-invalid={errors[f.name] ? "true" : undefined} />
            </div>
          {:else if f.control === "json"}
            <textarea id={"in-" + f.name} bind:value={values[f.name]} oninput={changed} style="font-family: var(--font-mono)" aria-invalid={errors[f.name] ? "true" : undefined}></textarea>
          {:else if f.control === "toggle"}
            <label class="row" for={"in-" + f.name}><input id={"in-" + f.name} type="checkbox" role="switch" checked={values[f.name] === true} onchange={(e) => { values[f.name] = e.currentTarget.checked; changed(); }} />{f.label}</label>
          {:else if f.control === "select" || (f.control === "text" && f.options?.length)}
            <select id={"in-" + f.name} bind:value={values[f.name]} onchange={changed} aria-invalid={errors[f.name] ? "true" : undefined}>
              <option value="">{t("none")}</option>
              {#each f.options ?? [] as o}<option value={o}>{o}</option>{/each}
            </select>
          {:else if f.control === "belongsTo" && f.target}
            <Combobox id={"in-" + f.name} mode="single" value={String(values[f.name] ?? "")} options={options[f.target] ?? []} disabled={Boolean(f.readonly)} invalid={Boolean(errors[f.name])} onchange={(v) => { values[f.name] = v; changed(); }} onsearch={(q) => searchOptions(f.target!, q)} />
          {:else if f.control === "manyToMany" && f.target}
            <Combobox id={"in-" + f.name} mode="multiple" value={Array.isArray(values[f.name]) ? values[f.name] : []} options={options[f.target] ?? []} disabled={Boolean(f.readonly)} invalid={Boolean(errors[f.name])} onchange={(v) => { values[f.name] = v; changed(); }} onsearch={(q) => searchOptions(f.target!, q)} />
          {:else if f.control === "number" || f.control === "money" || f.control === "decimal"}
            <input id={"in-" + f.name} type="number" step={f.control === "number" && f.type === "integer" ? "1" : "any"} bind:value={values[f.name]} oninput={changed} aria-invalid={errors[f.name] ? "true" : undefined} />
          {:else if tc(f) === "date"}
            <input id={"in-" + f.name} type="date" bind:value={values[f.name]} oninput={changed} />
          {:else if tc(f) === "datetime"}
            <input id={"in-" + f.name} type="datetime-local" bind:value={values[f.name]} oninput={changed} />
          {:else}
            <input id={"in-" + f.name} type={f.control === "email" ? "email" : f.control === "url" ? "url" : "text"} bind:value={values[f.name]} oninput={changed} aria-invalid={errors[f.name] ? "true" : undefined} />
          {/if}
          {#if errors[f.name]}<span class="error">{errText(errors[f.name])}</span>{/if}
        </fieldset>
      {/each}
    </div>
    {#if message}<div class="card-body" role="alert" style="color: var(--destructive); padding-top: 0">{message}</div>{/if}
    <div class="card-body row" style="border-top: 1px solid var(--border); justify-content: flex-end">
      <button type="button" onclick={() => { if (!dirty || confirm(t("unsaved"))) { dirty = false; navigate(editing ? "/r/" + rk + "/" + id : "/r/" + rk); } }}>{t("cancel")}</button>
      <button class="primary" type="submit" disabled={busy}><Icon name="check" />{editing ? t("save") : t("create")}</button>
    </div>
  </form>
{/if}

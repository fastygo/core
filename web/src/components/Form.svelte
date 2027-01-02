<script lang="ts">
  import { tick } from "svelte";
  import Icon from "../lib/Icon.svelte";
  import Combobox from "./Combobox.svelte";
  import Lightbox from "./Lightbox.svelte";
  import RichEditor from "./RichEditor.svelte";
  import Attributes from "./Attributes.svelte";
  import { api, base, ApiError, type Field, type FormSection, type Resource, type Row } from "../lib/api";
  import { temporalControl, fieldDateTimeInput, saveFieldDateTime } from "../lib/temporal";
  import { app, t, toast } from "../lib/state.svelte";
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
  let activeSection = $state(0);
  let mdPreview = $state<Record<string, boolean>>({});
  let serverPreviews = $state<Record<string, string>>({});
  $effect(() => {
    if (!resource) return;
    let stale = false;
    const requested: Record<string, string> = {};
    for (const f of resource.fields) {
      if (f.control === "markdown" && mdPreview[f.name]) requested[f.name] = String(values[f.name] ?? "");
    }
    for (const [name, markdown] of Object.entries(requested)) {
      api("/markdown/preview", { method: "POST", json: { markdown }, independent: true })
        .then((out) => { if (!stale) serverPreviews[name] = out.html ?? ""; })
        .catch(() => { if (!stale) serverPreviews[name] = ""; });
    }
    return () => { stale = true; };
  });
  let editLocale = $state<Record<string, string>>({});
  let lightbox = $state<string | null>(null);
  let lightboxField = $state("");
  const locales = $derived(app.locales.map((l) => l.code));

  function initial(f: Field, v: any) {
    if (f.attributeSets?.length) return v && typeof v === "object" && !Array.isArray(v) ? { ...v } : {};
    if (f.translatable) {
      if (v && typeof v === "object" && !Array.isArray(v)) return { ...v };
      return v ? { [app.locale]: String(v) } : Object.fromEntries(app.locales.map((l) => [l.code, ""]));
    }
    if (f.control === "toggle") return v === true;
    if (f.type === "money" && typeof v === "number") return v / 100;
    if (f.control === "manyToMany" || f.control === "gallery") return Array.isArray(v) ? [...v] : [];
    if (f.control === "repeater") return Array.isArray(v) ? v.map((x) => (x && typeof x === "object" ? { ...x } : {})) : [];
    if (f.control === "json") return v === undefined || v === null ? "" : JSON.stringify(v, null, 2);
    const temporal = temporalControl(f, v);
    if (temporal === "datetime" && typeof v === "string") return fieldDateTimeInput(f, v, app.timezone);
    if (v === null || v === undefined) return "";
    return v;
  }

  const tc = (f: Field) => temporalControl(f, record?.data[f.name]);

  function isVisible(f: Field): boolean {
    const cond = f.visibleWhen;
    if (!cond) return true;
    const cur = values[cond.field];
    if (cond.equals !== undefined) return cur === cond.equals;
    if (cond.notEquals !== undefined) return cur !== cond.notEquals;
    return true;
  }

  const layoutMode = $derived.by(() => {
    if (!resource) return "plain";
    if (resource.formLayout) return resource.formLayout;
    if (resource.fields.some((f) => (f.step ?? 0) > 0)) return "wizard";
    if (resource.formSections?.length || resource.fields.some((f) => f.section)) return "sections";
    return "plain";
  });

  const sections = $derived.by((): { id: string; title: string; description?: string; fields: Field[] }[] => {
    if (!resource) return [];
    const byName = new Map(resource.fields.map((f) => [f.name, f]));
    if (resource.formSections?.length) {
      const used = new Set<string>();
      const out = resource.formSections.map((s: FormSection) => {
        const fs = (s.fields?.length ? s.fields.map((n) => byName.get(n)).filter(Boolean) as Field[] : resource!.fields.filter((f) => f.section === s.id));
        fs.forEach((f) => used.add(f.name));
        return { id: s.id, title: s.title, description: s.description, fields: fs };
      });
      const rest = resource.fields.filter((f) => !used.has(f.name));
      if (rest.length) out.push({ id: "_other", title: t("details"), description: undefined, fields: rest });
      return out;
    }
    if (layoutMode === "wizard") {
      const steps = Array.from(new Set(resource.fields.map((f) => f.step || 1))).sort((a, b) => a - b);
      return steps.map((st) => ({ id: "step-" + st, title: t("step") + " " + st, fields: resource!.fields.filter((f) => (f.step || 1) === st) }));
    }
    if (layoutMode === "sections" || layoutMode === "tabs") {
      const names = Array.from(new Set(resource.fields.map((f) => f.section || t("details"))));
      return names.map((n) => ({ id: n, title: n, fields: resource!.fields.filter((f) => (f.section || t("details")) === n) }));
    }
    return [{ id: "all", title: "", fields: resource.fields }];
  });

  $effect(() => {
    const d = dataset, c = collection, rid = id;
    (async () => {
      message = "";
      activeSection = 0;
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
      for (const f of resource!.fields) vals[f.name] = initial(f, record ? record.data[f.name] : f.hasDefault ? f.default : undefined);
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

  async function moveRepeater(name: string, idx: number, delta: number, e: MouseEvent) {
    const list = Array.isArray(values[name]) ? [...values[name]] : [];
    const to = idx + delta;
    if (to < 0 || to >= list.length) return;
    const form = (e.currentTarget as HTMLElement).closest("form");
    [list[idx], list[to]] = [list[to], list[idx]];
    values[name] = list;
    changed();
    await tick();
    if (!form) return;
    const item = Array.from(form.querySelectorAll<HTMLElement>("[data-repeater]")).find(
      (el) => el.dataset.repeater === name && el.dataset.index === String(to),
    );
    if (!item) return;
    const direction = delta < 0 ? "up" : "down";
    const opposite = delta < 0 ? "down" : "up";
    const control =
      item.querySelector<HTMLButtonElement>('[data-repeater-control="' + direction + '"]:not(:disabled)') ??
      item.querySelector<HTMLButtonElement>('[data-repeater-control="' + opposite + '"]:not(:disabled)');
    control?.focus();
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    errors = {};
    message = "";
    const data: Record<string, any> = {};
    for (const f of resource!.fields) {
      if (f.readonly) continue;
      let v = values[f.name];
      if (f.attributeSets?.length) {
        const set = f.attributeSetField ? f.attributeSets.find((s) => s.name === values[f.attributeSetField!]) : f.attributeSets[0];
        const attrs: Record<string, any> = {};
        for (const a of set?.attributes ?? []) {
          if (v && Object.prototype.hasOwnProperty.call(v, a.name)) attrs[a.name] = v[a.name];
        }
        if (!editing && !f.required && Object.keys(attrs).length === 0) continue;
        // Keep an absent or null attributes object unchanged when editing leaves it empty.
        const original = record?.data[f.name];
        if (editing && !f.required && Object.keys(attrs).length === 0 && (original === undefined || original === null)) continue;
        data[f.name] = attrs;
        continue;
      }
      if (!f.translatable) {
        if (tc(f) === "datetime") v = saveFieldDateTime(f, v, record?.data[f.name], app.timezone);
        if (f.type === "decimal" && v !== "" && v !== null && v !== undefined) v = String(v).trim().replace(",", ".");
        else if (f.control === "number" || f.control === "money" || f.control === "decimal") v = v === "" ? null : Number(String(v).replace(",", "."));
        if (f.type === "money" && typeof v === "number") v = Math.round(v * 100);
      }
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
        errors = err.fields ?? {};
        message = err.status === 409 && err.code !== "duplicate" && err.code !== "tenant_changed" ? t("conflict") : err.message;
        revealFirstError();
      } else message = String(err);
    } finally {
      busy = false;
    }
  }

  // Wizard/tabs: after a failed submit, jump to the first step that has an error.
  function sectionHasError(sec: { fields: Field[] }) {
    const keys = Object.keys(errors);
    return sec.fields.some((f) => keys.some((k) => k === f.name || k.startsWith(f.name + ".")));
  }
  function revealFirstError() {
    if (layoutMode !== "wizard" && layoutMode !== "tabs") return;
    const idx = sections.findIndex((sec) => sectionHasError(sec));
    if (idx >= 0) activeSection = idx;
  }

  function beforeUnload(e: BeforeUnloadEvent) { if (dirty) e.preventDefault(); }
  const full = (f: Field) => !!f.attributeSets?.length || ["textarea", "markdown", "repeater", "gallery", "json", "manyToMany"].includes(f.control);
  function wrapRich(name: string, openTag: string, closeTag: string) {
    const cur = String(values[name] ?? "");
    const el = document.getElementById("in-" + name) as HTMLTextAreaElement | null;
    const start = el?.selectionStart ?? cur.length;
    const end = el?.selectionEnd ?? cur.length;
    if (el && end > start) {
      values[name] = cur.slice(0, start) + openTag + cur.slice(start, end) + closeTag + cur.slice(end);
      changed();
      queueMicrotask(() => { el.focus(); el.setSelectionRange(start + openTag.length, end + openTag.length); });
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
    } catch (e) { toast(e instanceof Error ? e.message : String(e), true); }
  }
  async function uploadGallery(name: string, files: FileList | null) {
    if (!files?.length) return;
    const list: string[] = Array.isArray(values[name]) ? [...values[name]] : [];
    for (const file of Array.from(files)) {
      const fd = new FormData();
      fd.append("file", file);
      try {
        const out = await api("/uploads", { method: "POST", body: fd });
        list.push(out.digest);
      } catch (e) { toast(e instanceof Error ? e.message : String(e), true); }
    }
    values[name] = list;
    changed();
  }
  function addRepeaterItem(f: Field) {
    const arr = Array.isArray(values[f.name]) ? [...values[f.name]] : [];
    const blank: Record<string, any> = {};
    for (const sf of f.repeaterFields ?? [{ name: "value", label: "Value" }]) blank[sf.name] = "";
    arr.push(blank);
    values[f.name] = arr;
    changed();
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
  const fieldLoc = (name: string) => editLocale[name] ?? app.locale;
</script>

<svelte:window onbeforeunload={beforeUnload} />

{#snippet renderField(f: Field)}
  {#if isVisible(f)}
    <fieldset class={["field", { full: full(f) }]} disabled={f.readonly} style="border:0;margin:0;padding:0;min-width:0">
      {#if f.control !== "toggle"}<label for={"in-" + f.name}>{f.label}{#if f.required} *{/if}</label>{/if}
      {#if f.translatable}
        <div class="row" style="gap: 4px; margin-bottom: 4px">
          {#each locales as l}
            <button type="button" class={["sm", { primary: fieldLoc(f.name) === l }]} onclick={() => (editLocale[f.name] = l)}>{l.toUpperCase()}</button>
          {/each}
        </div>
        {#if f.control === "textarea" || f.control === "markdown"}
          <textarea id={"in-" + f.name} value={values[f.name]?.[fieldLoc(f.name)] ?? ""} oninput={(e) => { values[f.name] = { ...(values[f.name] ?? {}), [fieldLoc(f.name)]: e.currentTarget.value }; changed(); }}></textarea>
        {:else}
          <input id={"in-" + f.name} type="text" value={values[f.name]?.[fieldLoc(f.name)] ?? ""} oninput={(e) => { values[f.name] = { ...(values[f.name] ?? {}), [fieldLoc(f.name)]: e.currentTarget.value }; changed(); }} />
        {/if}
      {:else if f.control === "markdown"}
        <div class="row" style="gap: 4px; margin-bottom: 4px">
          <button type="button" class={["sm", { primary: !mdPreview[f.name] }]} onclick={() => (mdPreview[f.name] = false)}>{t("write")}</button>
          <button type="button" class={["sm", { primary: mdPreview[f.name] }]} onclick={() => (mdPreview[f.name] = true)}>{t("preview")}</button>
          {#if !f.readonly && !mdPreview[f.name]}
            <button type="button" class="icon ghost sm" aria-label="Bold" onmousedown={(e) => e.preventDefault()} onclick={() => wrapRich(f.name, "**", "**")}><Icon name="bold" small /></button>
            <button type="button" class="icon ghost sm" aria-label="Italic" onmousedown={(e) => e.preventDefault()} onclick={() => wrapRich(f.name, "*", "*")}><Icon name="italic" small /></button>
            <button type="button" class="icon ghost sm" aria-label="Heading" onmousedown={(e) => e.preventDefault()} onclick={() => wrapRich(f.name, "## ", "")}><Icon name="heading" small /></button>
            <button type="button" class="icon ghost sm" aria-label="List" onmousedown={(e) => e.preventDefault()} onclick={() => wrapRich(f.name, "- ", "")}><Icon name="list" small /></button>
            <button type="button" class="icon ghost sm" aria-label="Link" onmousedown={(e) => e.preventDefault()} onclick={() => wrapRich(f.name, "[", "](https://)")}><Icon name="link" small /></button>
          {/if}
        </div>
        {#if mdPreview[f.name]}
          <div class="card card-body markdown" style="min-height: 96px">{@html (serverPreviews[f.name] ?? "")}</div>
        {:else}
          <RichEditor id={"in-" + f.name} value={String(values[f.name] ?? "")} readonly={!!f.readonly} invalid={!!errors[f.name]} onchange={(md) => { values[f.name] = md; changed(); }} />
        {/if}
      {:else if f.control === "gallery"}
        <div class="stack" style="gap: 8px">
          <div class="row" style="flex-wrap: wrap; gap: 8px">
            {#each (Array.isArray(values[f.name]) ? values[f.name] : []) as d, idx}
              <div style="position: relative; width: 72px; height: 72px">
                <button type="button" class="ghost" style="padding: 0; width: 72px; height: 72px; border-radius: 6px; overflow: hidden" onclick={() => { lightboxField = f.name; lightbox = d; }}>
                  <img src={base + "/api/uploads/" + d} alt="" style="width: 72px; height: 72px; object-fit: cover; display: block" />
                </button>
                {#if !f.readonly}
                  <button type="button" class="sm danger" aria-label={t("remove")} style="position: absolute; top: 2px; inset-inline-end: 2px; padding: 0 4px; min-height: 20px" onclick={() => { values[f.name] = values[f.name].filter((_: unknown, i: number) => i !== idx); changed(); }}>×</button>
                {/if}
              </div>
            {/each}
          </div>
          {#if !f.readonly}
            <input id={"in-" + f.name} type="file" multiple onchange={(e) => uploadGallery(f.name, e.currentTarget.files)} aria-invalid={errors[f.name] ? "true" : undefined} />
          {/if}
        </div>
      {:else if f.control === "repeater"}
        <div class="stack" style="gap: 8px">
          {#each (Array.isArray(values[f.name]) ? values[f.name] : []) as item, idx}
            <div class="card card-body row" data-repeater={f.name} data-index={idx} style="gap: 8px; flex-wrap: wrap; align-items: flex-end">
              {#each f.repeaterFields ?? [{ name: "value", label: "Value" }] as sf}
                <div class="field" style="flex: 1; min-width: 140px">
                  <label for={"rep-" + f.name + "-" + idx + "-" + sf.name}>{sf.label}</label>
                  {#if sf.options?.length}
                    <select id={"rep-" + f.name + "-" + idx + "-" + sf.name} value={item[sf.name] ?? ""} onchange={(e) => { values[f.name][idx] = { ...item, [sf.name]: e.currentTarget.value }; values[f.name] = [...values[f.name]]; changed(); }}>
                      <option value="">{t("none")}</option>
                      {#each sf.options as o}<option value={o}>{o}</option>{/each}
                    </select>
                  {:else}
                    <input id={"rep-" + f.name + "-" + idx + "-" + sf.name} type={sf.type === "number" ? "number" : "text"} value={item[sf.name] ?? ""} oninput={(e) => { values[f.name][idx] = { ...item, [sf.name]: e.currentTarget.value }; values[f.name] = [...values[f.name]]; changed(); }} />
                  {/if}
                </div>
              {/each}
              {#if !f.readonly}
                <button type="button" class="icon sm" aria-label={t("moveUp")} disabled={idx === 0} data-repeater-control="up" onclick={(e) => moveRepeater(f.name, idx, -1, e)}><span style="display: inline-flex; transform: rotate(180deg)"><Icon name="chevron-down" /></span></button>
                <button type="button" class="icon sm" aria-label={t("moveDown")} disabled={idx === values[f.name].length - 1} data-repeater-control="down" onclick={(e) => moveRepeater(f.name, idx, 1, e)}><Icon name="chevron-down" /></button>
                <button type="button" class="sm danger" onclick={() => { values[f.name] = values[f.name].filter((_: unknown, i: number) => i !== idx); changed(); }}>{t("remove")}</button>
              {/if}
            </div>
          {/each}
          {#if !f.readonly}
            <div><button type="button" class="sm" onclick={() => addRepeaterItem(f)}><Icon name="plus" small />{t("addItem")}</button></div>
          {/if}
        </div>
      {:else if f.control === "textarea"}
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
      {:else if f.attributeSets?.length}
        <Attributes {f} value={values[f.name] ?? {}} selected={f.attributeSetField ? values[f.attributeSetField] : undefined} {errors} onchange={(v) => { values[f.name] = v; changed(); }} />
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
        <input id={"in-" + f.name} type={f.control === "email" ? "email" : f.control === "url" ? "url" : "text"} dir={f.control === "email" || f.control === "url" || /(phone|mobile|tel|email|code|uuid|sku)/i.test(f.name) || /id$/i.test(f.name) ? "ltr" : undefined} bind:value={values[f.name]} oninput={changed} aria-invalid={errors[f.name] ? "true" : undefined} />
      {/if}
      {#if errors[f.name]}<span class="error">{errText(errors[f.name])}</span>{/if}
    </fieldset>
  {/if}
{/snippet}

{#if resource}
  <div class="crumbs"><a href={href("/r/" + rk)}>{resource.label}</a><span>/</span><span>{editing ? t("edit") : t("new")}</span></div>
  <div class="page-head"><h1>{editing ? t("edit") : t("new")} · {resource.singular}</h1></div>
  <form class="card" onsubmit={submit} novalidate>
    {#if layoutMode === "tabs" || layoutMode === "wizard"}
      <div class="card-head row form-sections" style="gap: 6px; flex-wrap: wrap">
        {#each sections as sec, idx}
          <button type="button" class={["sm", { primary: activeSection === idx }]} onclick={() => (activeSection = idx)}>{layoutMode === "wizard" ? (idx + 1) + ". " : ""}{sec.title}{#if sectionHasError(sec)}<span class="badge danger step-error">!</span>{/if}</button>
        {/each}
      </div>
      {#if sections[activeSection]?.description}<div class="card-body muted" style="padding-bottom: 0">{sections[activeSection].description}</div>{/if}
      <div class="card-body form-grid">
        {#each sections[activeSection]?.fields ?? [] as f (f.name)}{@render renderField(f)}{/each}
      </div>
    {:else if layoutMode === "sections"}
      {#each sections as sec}
        <div class="card-head"><div><h2>{sec.title}</h2>{#if sec.description}<p class="muted" style="margin: 2px 0 0">{sec.description}</p>{/if}</div></div>
        <div class="card-body form-grid">
          {#each sec.fields as f (f.name)}{@render renderField(f)}{/each}
        </div>
      {/each}
    {:else}
      <div class="card-body form-grid">
        {#each resource.fields as f (f.name)}{@render renderField(f)}{/each}
      </div>
    {/if}
    {#if message}<div class="card-body" role="alert" style="color: var(--destructive); padding-top: 0">{message}</div>{/if}
    <div class="card-body row" style="border-top: 1px solid var(--border); justify-content: flex-end">
      <button type="button" onclick={() => { if (!dirty || confirm(t("unsaved"))) { dirty = false; navigate(editing ? "/r/" + rk + "/" + id : "/r/" + rk); } }}>{t("cancel")}</button>
      {#if layoutMode === "wizard" && activeSection > 0}
        <button type="button" class="wizard-nav" onclick={() => (activeSection -= 1)}>{t("back")}</button>
      {/if}
      {#if layoutMode === "wizard" && activeSection < sections.length - 1}
        <button type="button" class="primary wizard-nav" onclick={() => (activeSection += 1)}>{t("next")}</button>
      {:else}
        <button class="primary" type="submit" disabled={busy}><Icon name="check" />{editing ? t("save") : t("create")}</button>
      {/if}
    </div>
  </form>
{/if}

<Lightbox items={Array.isArray(values[lightboxField]) ? values[lightboxField] : []} current={lightbox} onclose={() => (lightbox = null)} />

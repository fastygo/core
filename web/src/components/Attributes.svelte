<script lang="ts">
  import type { Attribute, Field } from "../lib/api";
  import { t } from "../lib/state.svelte";

  let { f, value, selected, errors, onchange }: {
    f: Field;
    value: Record<string, any>;
    selected: any;
    errors: Record<string, string>;
    onchange: (value: Record<string, any>) => void;
  } = $props();

  const set = $derived(f.attributeSetField ? f.attributeSets?.find((s) => s.name === selected) : f.attributeSets?.[0]);

  function shown(a: Attribute) {
    if (value && Object.prototype.hasOwnProperty.call(value, a.name)) return value[a.name];
    return a.default ?? "";
  }

  function update(a: Attribute, raw: string) {
    const next = { ...(value ?? {}) };
    if (raw === "") delete next[a.name];
    else if (a.type === "integer" || a.type === "money") {
      const n = Number(raw);
      next[a.name] = Number.isFinite(n) ? n : raw;
    } else if (a.type === "boolean") next[a.name] = raw === "true";
    else next[a.name] = raw;
    onchange(next);
  }
</script>

<div class="stack" style="gap: 8px">
  {#if set}
    {#each set.attributes as a (a.name)}
      {const id = $derived("in-" + f.name + "." + a.name)}
      {const error = $derived(errors[f.name + "." + a.name])}
      {const current = $derived(shown(a))}
      <div class="field">
        <label for={id}>{a.label}{#if a.currency} ({a.currency}){/if}{#if a.required} *{/if}</label>
        {#if a.type === "text"}
          <textarea {id} value={current ?? ""} minlength={a.minLength} maxlength={a.maxLength} required={a.required} aria-invalid={error ? "true" : undefined} oninput={(e) => update(a, e.currentTarget.value)}></textarea>
        {:else if a.type === "enum"}
          <select {id} value={current ?? ""} required={a.required} aria-invalid={error ? "true" : undefined} onchange={(e) => update(a, e.currentTarget.value)}>
            <option value="">{t("none")}</option>
            {#each a.options ?? [] as o}<option value={o}>{o}</option>{/each}
          </select>
        {:else if a.type === "boolean"}
          <select {id} value={current === true || current === false ? String(current) : ""} required={a.required} aria-invalid={error ? "true" : undefined} onchange={(e) => update(a, e.currentTarget.value)}>
            <option value="">{t("none")}</option>
            <option value="true">true</option>
            <option value="false">false</option>
          </select>
        {:else if a.type === "integer" || a.type === "money"}
          <input {id} type="number" step="1" value={current ?? ""} min={a.minimum} max={a.maximum} required={a.required} aria-invalid={error ? "true" : undefined} oninput={(e) => update(a, e.currentTarget.value)} />
        {:else if a.type === "date" || a.type === "datetime"}
          <input {id} type={a.type === "date" ? "date" : "datetime-local"} value={current ?? ""} required={a.required} aria-invalid={error ? "true" : undefined} oninput={(e) => update(a, e.currentTarget.value)} />
        {:else}
          <input {id} type="text" value={current ?? ""} inputmode={a.type === "decimal" ? "decimal" : undefined} placeholder={a.type === "timestamp" ? "2026-01-01T00:00:00Z" : undefined} minlength={a.minLength} maxlength={a.maxLength} required={a.required} aria-invalid={error ? "true" : undefined} oninput={(e) => update(a, e.currentTarget.value)} />
        {/if}
        {#if error}<span class="error">{error === "required" ? t("required") : error}</span>{/if}
      </div>
    {/each}
  {/if}
</div>

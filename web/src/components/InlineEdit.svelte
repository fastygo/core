<script lang="ts">
  // Inline edit for spec-driven detail fields. Same PATCH endpoint, payload and
  // update/readonly policy as the handwritten Detail screen.
  import type { Snippet } from "svelte";
  import Icon from "../lib/Icon.svelte";
  import { api, type Field, type Resource, type Row } from "../lib/api";
  import { app, t, toast, can } from "../lib/state.svelte";
  import { localizeLabel } from "../lib/i18n";
  import { temporalControl, fieldDateTimeInput, saveFieldDateTime } from "../lib/temporal";

  let {
    record,
    resource,
    field,
    label = "",
    onsaved,
    children,
  }: {
    record: Row | undefined;
    resource: Resource | undefined;
    field: string;
    label?: string;
    onsaved?: () => void;
    children?: Snippet;
  } = $props();

  let editing = $state(false);
  let draft = $state<any>("");
  const f = $derived<Field | undefined>(resource?.fields.find((x) => x.name === field));
  const rk = $derived(resource ? resource.dataset + "/" + resource.collection : "");
  const allowed = $derived(
    !!record && !!resource && can(rk, "update") && !f?.readonly &&
      !["toggle", "belongsTo", "manyToMany", "markdown", "gallery", "repeater"].includes(f?.control ?? "") && !f?.translatable,
  );
  const shownLabel = $derived(localizeLabel(app.locale, label || f?.label || field));

  function start() {
    const original = record?.data?.[field];
    draft = f && temporalControl(f, original) === "datetime"
      ? fieldDateTimeInput(f, original, app.timezone)
      : f?.type === "money" && typeof original === "number" ? original / 100 : original ?? "";
    editing = true;
  }

  async function save() {
    if (!record) return;
    try {
      const original = record.data[field];
      let value = f && temporalControl(f, original) === "datetime" ? saveFieldDateTime(f, draft, original, app.timezone) : draft;
      if (f?.type === "money" && draft !== "" && draft !== null && !Number.isNaN(Number(String(draft).replace(",", ".")))) value = Math.round(Number(String(draft).replace(",", ".")) * 100);
      await api("/resources/" + rk + "/records/" + record.id, { method: "PATCH", json: { version: record.version, data: { [field]: value } } });
      editing = false;
      toast(t("saved"));
      onsaved?.();
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), true);
    }
  }
  const inputType = $derived(f && temporalControl(f, record?.data?.[field]) === "datetime" ? "datetime-local" : f && temporalControl(f, record?.data?.[field]) === "date" ? "date" : "text");
</script>

{#if editing}
  <input type={inputType} bind:value={draft} aria-label={shownLabel} onkeydown={(e) => { if (e.key === "Enter") save(); if (e.key === "Escape") editing = false; }} />
  <button class="sm primary" onclick={save}>{t("save")}</button>
  <button class="sm" onclick={() => (editing = false)}>{t("cancel")}</button>
{:else}
  {@render children?.()}
  {#if allowed}
    <button class="icon ghost sm" aria-label={t("edit") + " " + shownLabel} onclick={start}><Icon name="edit" small /></button>
  {/if}
{/if}

<script lang="ts">
  import Cell from "./Cell.svelte";
  import { app } from "../lib/state.svelte";
  import { localizeLabel } from "../lib/i18n";
  import { href } from "../lib/router.svelte";
  import type { Field, Resource, Row } from "../lib/api";

  export type RelatedGroup = { resource: Resource; field: string; records: Row[]; total: number };
  let { related = [] }: { related?: RelatedGroup[] } = $props();

  function relatedTitle(res: Resource, row: Row, name: string): string {
    const v = row.data[name + "__label"] ?? row.data[name];
    if (v === null || v === undefined || v === "") return row.id;
    return Array.isArray(v) ? v.join(", ") : String(v);
  }
  function relatedLabel(f: Field): string {
    if (f.name === "contactId") return app.locale === "ru" ? "Контакт" : "Contact";
    if (f.name === "dealId") return app.locale === "ru" ? "ID сделки" : localizeLabel(app.locale, f.label);
    if (f.name === "occurredAt" && app.locale === "ru") return "Время";
    return localizeLabel(app.locale, f.label);
  }
</script>

{#each related as rel}
  <section class="card">
    <div class="card-head"><h2>{localizeLabel(app.locale, rel.resource.label)}</h2><span class="badge">{rel.total}</span></div>
    <div class="table-wrap">
      <table class="data">
        <thead><tr>{#each rel.resource.fields.slice(0, 5) as f}<th>{relatedLabel(f)}</th>{/each}</tr></thead>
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

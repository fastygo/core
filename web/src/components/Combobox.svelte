<script lang="ts">
  import Icon from "../lib/Icon.svelte";

  export type Option = { id: string; label: string };
  let {
    id,
    mode = "single",
    value,
    options = [],
    disabled = false,
    invalid = false,
    onchange,
    onsearch,
  }: {
    id: string;
    mode?: "single" | "multiple";
    value: string | string[];
    options: Option[];
    disabled?: boolean;
    invalid?: boolean;
    onchange: (next: string | string[]) => void;
    /** Asks the server for options matching the typed text, so matches beyond the first page are found. */
    onsearch?: (q: string) => void;
  } = $props();

  let query = $state("");
  let typing = $state(false);
  let open = $state(false);
  let activeIdx = $state(0);

  const selectedIds = $derived(mode === "multiple" ? (Array.isArray(value) ? value : []) : (typeof value === "string" && value ? [value] : []));
  const labelFor = (optId: string) => options.find((o) => o.id === optId)?.label ?? optId;
  // Single mode shows the selected label as normal input text while the user is not typing.
  const shown = $derived(mode === "single" && !typing && selectedIds[0] ? labelFor(selectedIds[0]) : query);
  const filtered = $derived(
    options.filter((o) => {
      if (mode === "multiple" && selectedIds.includes(o.id)) return false;
      const q = typing ? query.trim().toLowerCase() : "";
      return !q || o.label.toLowerCase().includes(q) || o.id.toLowerCase().includes(q);
    }).slice(0, 50)
  );

  function pick(opt: Option) {
    if (mode === "multiple") {
      onchange([...selectedIds, opt.id]);
      query = "";
    } else {
      onchange(opt.id);
      query = "";
      typing = false;
      open = false;
    }
  }

  function remove(optId: string) {
    if (mode === "multiple") {
      onchange(selectedIds.filter((x) => x !== optId));
    } else {
      onchange("");
      query = "";
      typing = false;
    }
  }

  function onkey(e: KeyboardEvent) {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      open = true;
      activeIdx = Math.min(filtered.length - 1, activeIdx + 1);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      activeIdx = Math.max(0, activeIdx - 1);
    } else if (e.key === "Enter" && open && filtered[activeIdx]) {
      e.preventDefault();
      pick(filtered[activeIdx]);
    } else if (e.key === "Escape") {
      open = false;
    } else if (e.key === "Backspace" && !query && mode === "multiple" && selectedIds.length > 0) {
      remove(selectedIds[selectedIds.length - 1]);
    }
  }
</script>

<div class="combobox" style="position: relative">
  {#if mode === "multiple" && selectedIds.length}
    <div class="row" style="margin-bottom: 4px; gap: 4px">
      {#each selectedIds as sid (sid)}
        <span class="badge" style="gap: 4px">
          {labelFor(sid)}
          {#if !disabled}
            <button type="button" class="ghost" style="min-height: 16px; padding: 0; border: 0" aria-label={"Remove " + labelFor(sid)} onclick={() => remove(sid)}><Icon name="close" small /></button>
          {/if}
        </span>
      {/each}
    </div>
  {/if}
  <div class="row" style="gap: 4px; flex-wrap: nowrap">
    <input
      {id}
      type="text"
      role="combobox"
      aria-expanded={open}
      aria-controls={id + "-list"}
      aria-invalid={invalid ? "true" : undefined}
      {disabled}
      value={shown}
      onfocus={() => { open = true; activeIdx = 0; }}
      onblur={() => setTimeout(() => { open = false; typing = false; query = ""; }, 150)}
      oninput={(e) => { query = e.currentTarget.value; typing = true; open = true; activeIdx = 0; onsearch?.(query.trim()); }}
      onkeydown={onkey}
    />
    {#if mode === "single" && selectedIds[0] && !disabled}
      <button type="button" class="icon ghost sm" aria-label="Clear" onclick={() => remove(selectedIds[0])}><Icon name="close" small /></button>
    {/if}
  </div>
  {#if open && filtered.length > 0 && !disabled}
    <div id={id + "-list"} role="listbox" class="menu-list" style="left: 0; right: 0; max-height: 220px; overflow: auto">
      {#each filtered as opt, i (opt.id)}
        <button
          type="button"
          role="option"
          aria-selected={selectedIds.includes(opt.id)}
          class={{ active: i === activeIdx }}
          onmousedown={(e) => { e.preventDefault(); pick(opt); }}
        >{opt.label}</button>
      {/each}
    </div>
  {/if}
</div>

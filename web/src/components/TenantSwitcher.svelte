<script lang="ts">
  import { tick } from "svelte";
  import Icon from "../lib/Icon.svelte";
  import { app, t, switchTenant, toast } from "../lib/state.svelte";

  let { onnavigate }: { onnavigate?: () => void } = $props();
  const uid = $props.id();
  let open = $state(false);
  let failed = $state(false);
  let query = $state("");
  let container: HTMLDivElement | undefined = $state();
  let trigger = $state<HTMLButtonElement>();
  let menu = $state<HTMLDivElement>();
  let search = $state<HTMLInputElement>();

  const label = $derived(!app.tenancy?.label || app.tenancy.label === "Workspace" ? t("workspace") : app.tenancy.label);
  const tenants = $derived(app.tenancy?.tenants ?? []);
  const filtered = $derived(tenants.filter((x) => x.name.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase())));
  const busy = $derived(app.tenantSwitching);

  function items(): HTMLButtonElement[] {
    return menu ? Array.from(menu.querySelectorAll<HTMLButtonElement>('[role="menuitemradio"]')) : [];
  }

  function focusTrigger() {
    trigger?.focus({ preventScroll: true });
  }

  function position() {
    if (!open || !trigger || !menu) return;
    const rect = trigger.getBoundingClientRect();
    const maxWidth = Math.min(320, window.innerWidth - 16);
    menu.style.minWidth = Math.round(Math.min(rect.width, maxWidth)) + "px";
    menu.style.maxWidth = Math.round(maxWidth) + "px";
    menu.style.width = "";
    const naturalWidth = menu.getBoundingClientRect().width;
    menu.style.width = Math.min(Math.round(maxWidth), Math.ceil(naturalWidth)) + "px";
    const width = menu.getBoundingClientRect().width;
    const height = menu.getBoundingClientRect().height;
    let left = Math.max(8, Math.min(rect.left, window.innerWidth - width - 8));
    let top = rect.bottom;
    if (top + 8 + height > window.innerHeight - 8 && rect.top - 8 - height >= 8) {
      top = rect.top - 8 - height - 8;
    }
    menu.style.left = Math.round(left) + "px";
    menu.style.top = Math.round(top) + "px";
  }

  async function openMenu() {
    if (!open) {
      query = "";
      open = true;
      await tick();
    }
    if (!menu) return;
    if (typeof menu.showPopover === "function" && !menu.matches(":popover-open")) menu.showPopover();
    position();
    if (search) search.focus({ preventScroll: true });
    else {
      const list = items();
      (list.find((x) => x.getAttribute("aria-checked") === "true") ?? list[0])?.focus({ preventScroll: true });
    }
  }

  function closeMenu(restoreFocus = true) {
    if (!open) return;
    if (menu && typeof menu.hidePopover === "function" && menu.matches(":popover-open")) menu.hidePopover();
    open = false;
    query = "";
    if (restoreFocus) focusTrigger();
  }

  async function choose(id: string) {
    closeMenu();
    if (!id || id === app.tenancy?.current.id || app.tenantSwitching) return;
    failed = false;
    focusTrigger();
    await tick();
    focusTrigger();
    try {
      await switchTenant(id);
      await tick();
      focusTrigger();
      onnavigate?.();
    } catch (err) {
      failed = true;
      await tick();
      focusTrigger();
      toast(err instanceof Error && err.message ? err.message : t("workspaceSwitchFailed"), true);
    }
  }

  function triggerKey(e: KeyboardEvent) {
    if (e.key === "ArrowDown" || e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      void openMenu();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      void openMenu();
    } else if (e.key === "Escape" && open) {
      e.preventDefault();
      e.stopPropagation();
      closeMenu();
    }
  }

  function menuKey(e: KeyboardEvent) {
    const list = items();
    const index = list.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      closeMenu();
      return;
    }
    if (e.key === "Tab") {
      closeMenu(false);
      return;
    }
    const inSearch = e.target === search;
    if (e.key === "ArrowDown") {
      e.preventDefault();
      list[index < 0 ? 0 : (index + 1) % list.length]?.focus();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      list[index <= 0 ? list.length - 1 : index - 1]?.focus();
    } else if (!inSearch && e.key === "Home") {
      e.preventDefault();
      list[0]?.focus();
    } else if (!inSearch && e.key === "End") {
      e.preventDefault();
      list[list.length - 1]?.focus();
    } else if (e.key === "Enter") {
      e.preventDefault();
      e.stopPropagation();
      if (index >= 0) void choose(list[index].dataset.tenant ?? "");
      else if (inSearch && list.length === 1) void choose(list[0].dataset.tenant ?? "");
    }
  }

  function initials(name: string): string {
    return name.trim().split(/\s+/).slice(0, 2).map((part) => Array.from(part)[0] ?? "").join("").toLocaleUpperCase();
  }
</script>

<svelte:window
  onclick={(e) => { if (open && container && e.composedPath().indexOf(container) === -1) closeMenu(false); }}
  onresize={position}
  onscrollcapture={(e) => { if (open && menu && e.target instanceof Node && menu.contains(e.target)) return; position(); }}
/>

{#if app.tenancy && tenants.length > 0}
  <div class="tenant-switch menu" bind:this={container} data-state={busy ? "loading" : failed ? "error" : "default"}>
    <span class="tenant-label" id={uid + "-label"}>{label}</span>
    {#if tenants.length > 1}
      <button
        type="button"
        class="tenant-trigger"
        bind:this={trigger}
        aria-labelledby={uid + "-label " + uid + "-current"}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? uid + "-menu" : undefined}
        aria-busy={busy ? "true" : "false"}
        data-error={failed ? "true" : undefined}
        title={app.tenancy.current.name}
        onclick={() => open ? closeMenu() : openMenu()}
        onkeydown={triggerKey}
      >
        <span class="tenant-avatar" aria-hidden="true">{initials(app.tenancy.current.name)}</span>
        <span class="tenant-name" id={uid + "-current"} title={app.tenancy.current.name}>{app.tenancy.current.name}</span>
        {#if busy}
          <span class="tenant-spinner" aria-hidden="true"><Icon name="loading" small /></span>
        {:else}
          <span class="tenant-chevron" aria-hidden="true"><Icon name="chevron-down" small /></span>
        {/if}
      </button>
      {#if open}
        <!-- svelte-ignore a11y_interactive_supports_focus -->
        <div
          class="menu-list tenant-menu"
          id={uid + "-menu"}
          role="menu"
          aria-labelledby={uid + "-label"}
          tabindex="-1"
          popover="manual"
          bind:this={menu}
          onkeydown={menuKey}
        >
          {#if tenants.length > 7}
            <input
              type="search"
              class="tenant-search"
              bind:this={search}
              bind:value={query}
              aria-label={t("search")}
              placeholder={t("search")}
              oninput={async () => { await tick(); position(); }}
            />
          {/if}
          {#each filtered as item (item.id)}
            <button
              type="button"
              class="tenant-item"
              role="menuitemradio"
              aria-checked={item.id === app.tenancy.current.id}
              data-tenant={item.id}
              tabindex="-1"
              title={item.name}
              onclick={() => choose(item.id)}
            >
              <span class="tenant-name" title={item.name}>{item.name}</span>
              {#if item.id === app.tenancy?.current.id}
                <span class="tenant-check" aria-hidden="true"><Icon name="check" small /></span>
              {/if}
            </button>
          {:else}
            <div class="tenant-empty">{t("empty")}</div>
          {/each}
        </div>
      {/if}
    {:else}
      <div class="tenant-single" title={app.tenancy.current.name}>
        <span class="tenant-avatar" aria-hidden="true">{initials(app.tenancy.current.name)}</span>
        <span class="tenant-name" title={app.tenancy.current.name}>{app.tenancy.current.name}</span>
      </div>
    {/if}
  </div>
{/if}

<script lang="ts">
  import type { Component } from "svelte";
  let { load, props = {} }: { load: () => Promise<{ default: Component<any> }>; props?: Record<string, any> } = $props();
  let Comp = $state<Component<any> | null>(null);
  $effect(() => {
    let active = true;
    load().then((m) => { if (active) Comp = m.default; });
    return () => { active = false; };
  });
</script>
{#if Comp}<Comp {...props} />{:else}<div class="skeleton"></div>{/if}

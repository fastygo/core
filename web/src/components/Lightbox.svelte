<script lang="ts">
  // Image lightbox built on the shared modal Dialog: previous/next buttons,
  // Left/Right arrow keys (mirrored in RTL) and horizontal swipe.
  import Dialog from "./Dialog.svelte";
  import Icon from "../lib/Icon.svelte";
  import { base } from "../lib/api";
  import { t } from "../lib/state.svelte";

  let { items = [], current = null, onclose }: { items?: string[]; current?: string | null; onclose: () => void } = $props();

  let index = $state(0);
  $effect(() => {
    if (current) {
      const i = items.indexOf(current);
      index = i >= 0 ? i : 0;
    }
  });
  const list = $derived(items.length ? items : current ? [current] : []);
  const shown = $derived(list[Math.min(index, Math.max(0, list.length - 1))] ?? current ?? "");
  const many = $derived(list.length > 1);

  function step(delta: number) {
    if (!many) return;
    index = (index + delta + list.length) % list.length;
  }
  function rtl() {
    return typeof document !== "undefined" && document.documentElement.dir === "rtl";
  }
  function keydown(e: KeyboardEvent) {
    if (e.key === "ArrowLeft") { e.preventDefault(); step(rtl() ? 1 : -1); }
    else if (e.key === "ArrowRight") { e.preventDefault(); step(rtl() ? -1 : 1); }
  }
  let startX: number | null = null;
  function down(e: PointerEvent) { startX = e.clientX; }
  function up(e: PointerEvent) {
    if (startX === null) return;
    const dx = e.clientX - startX;
    startX = null;
    if (Math.abs(dx) < 40) return;
    const forward = dx < 0;
    step(forward !== rtl() ? 1 : -1);
  }
</script>

<svelte:window onkeydown={(e) => { if (current) keydown(e); }} />

<Dialog open={current !== null} label={t("preview")} {onclose}>
  <div class="lightbox-head">
    {#if many}<span class="muted ltr" dir="ltr">{index + 1} / {list.length}</span>{/if}
    <button type="button" class="sm" onclick={() => onclose()}>{t("close")}</button>
  </div>
  <div class="lightbox-stage" onpointerdown={down} onpointerup={up} role="presentation">
    {#if many}
      <button type="button" class="icon" aria-label={t("previous")} onclick={() => step(-1)}><Icon name="chevron-left" /></button>
    {/if}
    <img src={base + "/api/uploads/" + shown} alt="" draggable="false" />
    {#if many}
      <button type="button" class="icon" aria-label={t("next")} onclick={() => step(1)}><Icon name="chevron-right" /></button>
    {/if}
  </div>
</Dialog>

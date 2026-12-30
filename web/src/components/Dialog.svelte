<script lang="ts">
  // Shared modal Dialog / bottom Sheet, following packages/specs/design/components/dialog.json
  // and sheet.json: native top-layer <dialog> opened with showModal() (focus trap, inert page),
  // Escape closes, initial focus moves inside, focus returns to the opener on close.
  // Below the existing sm breakpoint (640px) it renders as the sheet "bottom" variant.
  import { onDestroy, type Snippet } from "svelte";

  let {
    open = false,
    sheet = false,
    label,
    labelledby,
    onclose,
    children,
    footer,
  }: {
    open?: boolean;
    sheet?: boolean;
    label?: string;
    labelledby?: string;
    onclose: () => void;
    children: Snippet;
    footer?: Snippet;
  } = $props();

  let el = $state<HTMLDialogElement | null>(null);
  let opener: HTMLElement | null = null;

  $effect(() => {
    const d = el;
    if (!d) return;
    if (open && !d.open) {
      opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
      d.showModal();
      const first = d.querySelector<HTMLElement>("[autofocus], input:not([type=hidden]), select, textarea, button, a[href]");
      (first ?? d).focus();
    } else if (!open && d.open) {
      d.close();
    }
  });

  function restore() {
    const back = opener;
    opener = null;
    if (back && back.isConnected) back.focus();
  }
  // Parents often unmount the dialog by clearing their state instead of closing it.
  onDestroy(() => restore());

  function closed() {
    restore();
    if (open) onclose();
  }

  function cancel(e: Event) {
    // Escape: the spec closes the dialog.
    e.preventDefault();
    el?.close();
  }

  function keydown(e: KeyboardEvent) {
    if (e.key !== "Tab" || !el) return;
    const items = Array.from(
      el.querySelectorAll<HTMLElement>('a[href], button:not([disabled]), input:not([disabled]):not([type=hidden]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'),
    ).filter((n) => n.offsetParent !== null || n === document.activeElement);
    if (!items.length) {
      e.preventDefault();
      el.focus();
      return;
    }
    const first = items[0];
    const last = items[items.length - 1];
    const active = document.activeElement;
    if (e.shiftKey && (active === first || active === el)) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && active === last) {
      e.preventDefault();
      first.focus();
    }
  }
</script>

{#if open}
  <dialog
    bind:this={el}
    class={sheet ? "modal sheet" : "modal"}
    tabindex="-1"
    aria-modal="true"
    aria-label={labelledby ? undefined : label}
    aria-labelledby={labelledby}
    onclose={closed}
    oncancel={cancel}
    onkeydown={keydown}
    onclick={(e) => { if (e.target === el) el?.close(); }}
  >
    <div class="modal-body">{@render children()}</div>
    {#if footer}<div class="modal-footer">{@render footer()}</div>{/if}
  </dialog>
{/if}

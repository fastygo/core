<script lang="ts">
  // EditorY (ui8kit/editory, Svelte 5) for Markdown / rich-text fields.
  // The underlying <textarea> stays in the form as the no-JS and fallback control; it is hidden
  // once the editor has mounted. The editor reads and writes Markdown, which the server sanitizes.
  import { onMount } from "svelte";
  // EditorY stylesheet is loaded with the lazy editor chunk (see onMount).
  import MediaPicker, { type MediaChoice } from "./MediaPicker.svelte";
  import { app, t } from "../lib/state.svelte";

  let {
    id,
    value = "",
    readonly = false,
    invalid = false,
    onchange,
  }: { id: string; value?: string; readonly?: boolean; invalid?: boolean; onchange: (markdown: string) => void } = $props();

  let Editor = $state<any>(null);
  let failed = $state(false);
  let pickerOpen = $state(false);
  let resolvePick: ((c: MediaChoice | null) => void) | null = null;

  onMount(async () => {
    try {
      const [, mod] = await Promise.all([import("@ui8kit/editory-svelte/style.css"), import("@ui8kit/editory-svelte")]);
      Editor = mod.EditorY;
    } catch {
      failed = true;
    }
  });

  function pickImage(): Promise<MediaChoice | null> {
    pickerOpen = true;
    return new Promise((resolve) => { resolvePick = resolve; });
  }
  function finishPick(choice: MediaChoice | null) {
    pickerOpen = false;
    resolvePick?.(choice);
    resolvePick = null;
  }

  const ruLabels = {
    paragraph: "Абзац", undo: "Отменить", redo: "Повторить", imageHeading: "Вставить изображение",
    insertImage: "Вставить изображение", editImage: "Изменить изображение", imageUrl: "Адрес изображения",
    imageAlt: "Альтернативный текст", cancel: "Отмена", apply: "Применить",
  };
</script>

<div class={["adminity-editory", !!Editor && "editory-mounted"]} data-rich-editor={id}>
  {#if Editor}
    <Editor
      markdown={value ?? ""}
      readonly={readonly}
      labels={app.locale === "ru" ? ruLabels : undefined}
      onMarkdown={(next: string) => { if (next !== value) onchange(next); }}
      pickImage={readonly ? undefined : pickImage}
      pickImageLabel={t("editor.chooseFromMedia")}
    />
  {/if}
  <textarea
    {id}
    class="editory-fallback"
    value={value ?? ""}
    readonly={readonly}
    oninput={(e) => onchange(e.currentTarget.value)}
    style="font-family: var(--font-mono)"
    aria-invalid={invalid ? "true" : undefined}
    data-editory-failed={failed ? "true" : undefined}
  ></textarea>
</div>

<MediaPicker open={pickerOpen} onpick={(c) => finishPick(c)} onclose={() => finishPick(null)} />

<style>
  .adminity-editory.editory-mounted .editory-fallback { display: none; }
  :global(.media-picker-grid) { display: grid; grid-template-columns: repeat(auto-fill, minmax(120px, 1fr)); gap: 8px; list-style: none; padding: 0; margin: 0; }
  :global(.media-picker-item) { display: flex; flex-direction: column; gap: 4px; width: 100%; text-align: start; }
  :global(.media-picker-item img) { width: 100%; aspect-ratio: 4 / 3; object-fit: cover; }
</style>

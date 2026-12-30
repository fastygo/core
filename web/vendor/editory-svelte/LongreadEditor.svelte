<script lang="ts">
  import { onMount, onDestroy, tick, untrack } from "svelte";
  import {
    createEditor,
    editorMarkdown,
    emptyFigure,
    normalizeFigure,
    emptyFrontmatter,
    parseFrontmatter,
    serializeDocument,
    safeImageURL,
    safeLinkURL,
    unsupportedMarkdown,
    topBlock,
    duplicateBlock,
    moveSelectedBlock,
    beginBlockDrag,
    mergeLabels,
    getEditorSnapshot,
    getEditorCommands,
    applyBlockCommand,
    tablerIconPaths,
    type Editor,
    type FigureAttrs,
    type FrontmatterFields,
    type EditorLabels,
    type EditorIconName,
  } from "editory";
  import {
    Box,
    Button,
    Dialog,
    Form,
    Icon,
    Input,
    Label,
    Select,
    SelectOption,
    Text,
    Textarea,
  } from "./kit/ui/index.svelte";
  import "./longread.css";

  let {
    markdown = "",
    labels: customLabels,
    onMarkdown,
    readonly = false,
    title = "",
    onOpenMarkdown,
    onLocalLink,
    onInsertReady,
    pickImage,
    pickImageLabel = "Choose from media library",
  }: {
    markdown?: string;
    labels?: Partial<EditorLabels>;
    onMarkdown: (s: string) => void;
    readonly?: boolean;
    title?: string;
    onOpenMarkdown?: () => void;
    onLocalLink?: (href: string) => void;
    onInsertReady?: (insert: ((s: string) => void) | null) => void;
    /** Optional host media picker. Resolves to an image URL and alt text, or null when cancelled. */
    pickImage?: () => Promise<{ src: string; alt?: string } | null>;
    pickImageLabel?: string;
  } = $props();

  let picking = $state(false);
  async function chooseImage() {
    if (!pickImage || picking) return;
    picking = true;
    try {
      const picked = await pickImage();
      if (picked && picked.src) {
        image = { ...image, src: picked.src, alt: picked.alt ?? image.alt };
      }
    } finally {
      picking = false;
    }
  }

  const btnBase =
    "inline-flex items-center justify-center gap-1.5 rounded-md px-2.5 py-1.5 text-sm font-medium transition-colors focus-visible:outline-2 focus-visible:outline-ring disabled:pointer-events-none disabled:opacity-40 cursor-pointer";
  const btnGhost =
    btnBase +
    " text-foreground hover:bg-accent hover:text-accent-foreground aria-pressed:bg-secondary aria-pressed:text-secondary-foreground";
  const btnOutline =
    btnBase +
    " border border-border bg-background text-foreground hover:bg-accent hover:text-accent-foreground";
  const btnPrimary =
    btnBase + " bg-primary text-primary-foreground hover:opacity-90";
  const fieldCls =
    "w-full rounded-md border border-input bg-background px-3 py-2 text-sm text-foreground focus-visible:outline-2 focus-visible:outline-ring";

  const labels = $derived(mergeLabels(customLabels));
  const id = "editory-" + crypto.randomUUID();
  let editor: Editor | null = null;
  let ready = $state(false);
  let revision = $state(0);
  let original = "";
  let lastEmitted = "";
  let seo = $state<FrontmatterFields>(emptyFrontmatter());
  let image = $state<FigureAttrs>(emptyFigure());
  let modal = $state("");
  let error = $state("");
  let linkURL = $state("");
  let linkText = $state("");
  let blockToolsOpen = $state(false);
  let manualMenu = $state(false);
  let search = $state("");
  let commandIndex = $state(0);
  let outlineOpen = $state(false);
  let unsupported = $state(false);
  let selection = $state({ from: 0, to: 0 });
  let imagePos = $state<number | null>(null);
  let previousFocus: HTMLElement | null = null;
  let bubble = $state({ top: 0, left: 0 });

  function positionBubble() {
    if (!editor || editor.state.selection.empty) return;
    try {
      const from = editor.view.coordsAtPos(editor.state.selection.from);
      const to = editor.view.coordsAtPos(editor.state.selection.to);
      bubble = {
        top: Math.max(8, Math.min(from.top, to.top) - 48),
        left: Math.max(
          8,
          Math.min(window.innerWidth - 240, (from.left + to.left) / 2 - 110),
        ),
      };
    } catch {
      /* Selection may be remapping during an external update. */
    }
  }

  const commands = $derived(getEditorCommands(labels));
  const ui = $derived.by(() => {
    revision;
    return ready ? getEditorSnapshot(editor) : getEditorSnapshot(null);
  });
  const menuOpen = $derived(
    !readonly && !unsupported && (manualMenu || ui.slash !== null),
  );
  const choices = $derived(
    commands.filter((c) =>
      (c.label + " " + c.id)
        .toLocaleLowerCase()
        .includes((manualMenu ? search : ui.slash || "").toLocaleLowerCase()),
    ),
  );

  $effect(() => {
    ui.slash;
    search;
    commandIndex = 0;
  });

  onMount(() => {
    const parsed = parseFrontmatter(markdown);
    seo = parsed.fields;
    original = markdown;
    lastEmitted = markdown;
    unsupported = unsupportedMarkdown(parsed.body);
    editor = createEditor({
      element: document.getElementById(id + "-mount"),
      content: unsupported ? "" : parsed.body,
      editable: !readonly && !unsupported,
      placeholder: labels.placeholder,
      editorLabel: labels.editorRegion,
      onTransaction: () => {
        changed();
        positionBubble();
      },
      onUpdate: emit,
      onKeyDown: keyDown,
    });
    ready = true;
    editor.view.dom.addEventListener("click", followLink);
    onInsertReady?.(insertMarkdown);
    window.addEventListener("scroll", positionBubble, true);
    window.addEventListener("resize", positionBubble);
  });

  onDestroy(() => {
    if (typeof window !== "undefined") {
      window.removeEventListener("scroll", positionBubble, true);
      window.removeEventListener("resize", positionBubble);
    }
    onInsertReady?.(null);
    editor?.view.dom.removeEventListener("click", followLink);
    editor?.destroy();
    editor = null;
  });

  $effect(() => {
    const incoming = markdown;
    if (!ready || !editor || incoming === lastEmitted) return;
    const parsed = parseFrontmatter(incoming);
    original = incoming;
    lastEmitted = incoming;
    seo = parsed.fields;
    unsupported = unsupportedMarkdown(parsed.body);
    const current = editor;
    if (!unsupported && editorMarkdown(current) !== parsed.body)
      current.commands.setContent(parsed.body, {
        contentType: "markdown",
        emitUpdate: false,
      });
    current.setEditable(!readonly && !unsupported, false);
    changed();
  });

  $effect(() => {
    if (ready && editor) editor.setEditable(!readonly && !unsupported, false);
  });

  function changed() {
    untrack(() => revision++);
  }

  function emit(next = editor) {
    if (!next || readonly || unsupported) return;
    lastEmitted = serializeDocument(seo, editorMarkdown(next), original);
    original = lastEmitted;
    onMarkdown(lastEmitted);
  }

  function insertMarkdown(text: string) {
    if (editor && !unsupported && !readonly) {
      editor
        .chain()
        .focus()
        .insertContent(text, { contentType: "markdown" })
        .run();
    }
  }

  function followLink(event: MouseEvent) {
    const anchor = (event.target as HTMLElement).closest("a");
    if (!anchor) return;
    const href = anchor.getAttribute("href") || "";
    if (readonly || event.ctrlKey || event.metaKey) {
      event.preventDefault();
      if (href.startsWith("contently://")) onLocalLink?.(href);
      else if (safeLinkURL(href))
        window.open(href, "_blank", "noopener,noreferrer");
    }
  }

  function keyDown(event: KeyboardEvent) {
    if (event.key === "Escape" && menuOpen) {
      manualMenu = false;
      if (ui.slash !== null)
        editor?.commands.deleteRange({
          from: editor.state.selection.$from.start(),
          to: editor.state.selection.to,
        });
      return true;
    }
    if (menuOpen && choices.length) {
      if (event.key === "ArrowDown" || event.key === "ArrowUp") {
        commandIndex =
          (commandIndex +
            (event.key === "ArrowDown" ? 1 : -1) +
            choices.length) %
          choices.length;
        return true;
      }
      if (event.key === "Enter") {
        addBlock(choices[commandIndex]?.id || choices[0].id);
        return true;
      }
    }
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k") {
      void openModal("link");
      return true;
    }
    return false;
  }

  function format(mark: string) {
    editor?.chain().focus().toggleMark(mark).run();
  }

  function addBlock(type: string) {
    if (!editor) return;
    if (ui.slash !== null) {
      editor.commands.deleteRange({
        from: editor.state.selection.$from.start(),
        to: editor.state.selection.to,
      });
    } else {
      const { pos, node } = topBlock(editor.state);
      if (node && (node.textContent || node.isAtom)) {
        const at = pos + node.nodeSize;
        editor
          .chain()
          .insertContentAt(at, { type: "paragraph" })
          .setTextSelection(at + 1)
          .run();
      }
    }
    manualMenu = false;
    search = "";
    if (type === "image") void openModal("image");
    else applyBlockCommand(editor, type);
  }

  function move(direction: -1 | 1) {
    if (!editor) return;
    const tr = moveSelectedBlock(editor.state, direction);
    if (tr) editor.view.dispatch(tr.scrollIntoView());
    editor.view.focus();
  }

  function duplicate() {
    if (!editor) return;
    const tr = duplicateBlock(editor.state);
    if (tr) editor.view.dispatch(tr.scrollIntoView());
    editor.view.focus();
  }

  function removeBlock() {
    if (!editor) return;
    const { pos, node } = topBlock(editor.state);
    if (node)
      editor
        .chain()
        .focus()
        .deleteRange({ from: pos, to: pos + node.nodeSize })
        .run();
  }

  function drag(event: PointerEvent) {
    if (editor) beginBlockDrag(editor, event);
  }

  async function openModal(mode: string) {
    if (!editor) return;
    selection = {
      from: editor.state.selection.from,
      to: editor.state.selection.to,
    };
    previousFocus = document.activeElement as HTMLElement;
    error = "";
    if (mode === "image") {
      imagePos = ui.figure ? editor.state.selection.from : null;
      image =
        imagePos !== null
          ? normalizeFigure(editor.state.doc.nodeAt(imagePos)?.attrs || {})
          : emptyFigure();
    }
    if (mode === "link") {
      editor.chain().extendMarkRange("link").run();
      selection = {
        from: editor.state.selection.from,
        to: editor.state.selection.to,
      };
      linkURL = editor.getAttributes("link").href || "";
      linkText = editor.state.doc.textBetween(selection.from, selection.to);
    }
    modal = mode;
    await tick();
    const dialog = document.getElementById(id + "-dialog") as HTMLDialogElement;
    dialog.showModal();
    dialog.querySelector<HTMLInputElement>("input,textarea")?.focus();
  }

  function closeModal(focusEditor = false) {
    (
      document.getElementById(id + "-dialog") as HTMLDialogElement | null
    )?.close();
    modal = "";
    if (focusEditor) editor?.commands.focus();
    else previousFocus?.focus();
  }

  function submitModal() {
    if (!editor) return;
    if (modal === "seo") {
      if (
        (seo.canonical && !/^https?:\/\/\S+$/i.test(seo.canonical)) ||
        (seo.ogImage && !safeImageURL(seo.ogImage))
      ) {
        error = labels.invalidURL;
        return;
      }
      lastEmitted = serializeDocument(
        seo,
        unsupported ? parseFrontmatter(original).body : editorMarkdown(editor),
        original,
      );
      original = lastEmitted;
      onMarkdown(lastEmitted);
      closeModal(true);
      return;
    }
    if (modal === "image") {
      if (!safeImageURL(image.src)) {
        error = labels.invalidURL;
        return;
      }
      const attrs = normalizeFigure({ ...image, src: image.src.trim() });
      if (imagePos !== null)
        editor
          .chain()
          .focus()
          .setNodeSelection(imagePos)
          .updateFigureImage(attrs)
          .run();
      else
        editor
          .chain()
          .focus()
          .setTextSelection(selection)
          .insertFigureImage(attrs)
          .run();
    } else {
      if (!safeLinkURL(linkURL)) {
        error = labels.invalidURL;
        return;
      }
      if (selection.from === selection.to)
        editor
          .chain()
          .focus()
          .setTextSelection(selection)
          .insertContent({
            type: "text",
            text: linkText || linkURL,
            marks: [{ type: "link", attrs: { href: linkURL.trim() } }],
          })
          .run();
      else
        editor
          .chain()
          .focus()
          .setTextSelection(selection)
          .setLink({ href: linkURL.trim() })
          .run();
    }
    closeModal(true);
  }

  function cancelModal() {
    if (modal === "seo") seo = parseFrontmatter(original).fields;
    closeModal();
  }

  function removeLink() {
    editor?.chain().focus().setTextSelection(selection).unsetLink().run();
    closeModal();
  }
</script>

{#snippet tablerIcon(name: EditorIconName | string)}
  <Icon size="sm" class="inline-flex shrink-0 items-center justify-center">
    <svg
      viewBox="0 0 24 24"
      fill="currentColor"
      aria-hidden="true"
      class="size-4"
    >
      {#each tablerIconPaths(name) as d}<path {d} />{/each}
    </svg>
  </Icon>
{/snippet}

<Box class="ui-longread">
  {#if !readonly}
    <Box
      class="ui-longread-toolbar"
      role="toolbar"
      aria-label={labels.toolbar}
    >
      <Button
        class={btnOutline}
        disabled={unsupported}
        expanded={manualMenu}
        onclick={() => (manualMenu = !manualMenu)}
      >
        {@render tablerIcon("plus")}
        {labels.addBlock}
      </Button>
      <Select
        class="h-8 rounded-md border border-border bg-background px-2 text-sm text-foreground"
        aria-label={labels.paragraph}
        value={ui.block}
        disabled={unsupported}
        onchange={(e: Event) => {
          if (editor)
            applyBlockCommand(
              editor,
              (e.currentTarget as HTMLSelectElement).value,
            );
        }}
      >
        {#each commands.filter((c) => c.id !== "horizontalRule" && c.id !== "image") as c}
          <SelectOption value={c.id} selected={ui.block === c.id}
            >{c.label}</SelectOption
          >
        {/each}
      </Select>
      <Box class="flex items-center gap-1">
        {#each [{ id: "bold", label: labels.bold }, { id: "italic", label: labels.italic }, { id: "strike", label: labels.strike }] as m}
          <Button
            class={btnGhost}
            aria-label={m.label}
            disabled={unsupported}
            pressed={ui.marks.includes(m.id)}
            onclick={() => format(m.id)}
          >
            {@render tablerIcon(m.id)}
          </Button>
        {/each}
        <Button
          class={btnGhost}
          disabled={unsupported}
          pressed={ui.marks.includes("link")}
          onclick={() => openModal("link")}
        >
          {@render tablerIcon("link")}
          {labels.link}
        </Button>
      </Box>
      <Box class="flex items-center gap-1">
        <Button
          class={btnGhost}
          aria-label={labels.undo}
          disabled={unsupported || !ui.canUndo}
          onclick={() => editor?.chain().focus().undo().run()}
        >
          {@render tablerIcon("undo")}
        </Button>
        <Button
          class={btnGhost}
          aria-label={labels.redo}
          disabled={unsupported || !ui.canRedo}
          onclick={() => editor?.chain().focus().redo().run()}
        >
          {@render tablerIcon("redo")}
        </Button>
      </Box>
      <Button
        class={btnGhost}
        disabled={unsupported}
        expanded={blockToolsOpen}
        onclick={() => (blockToolsOpen = !blockToolsOpen)}
      >
        {@render tablerIcon("grip")}
        {labels.dragBlock}
      </Button>
      {#if ui.figure}
        <Button class={btnOutline} onclick={() => openModal("image")}>
          {labels.editImage}
        </Button>
      {/if}
      <Button
        class={btnGhost}
        pressed={outlineOpen}
        onclick={() => (outlineOpen = !outlineOpen)}
      >
        {labels.outline}
      </Button>
      <Button class={btnGhost} onclick={() => openModal("seo")}>
        {labels.seoHeading}
      </Button>
    </Box>
  {/if}

  {#if ui.selected && !readonly && !modal && !unsupported}
    <Box
      class="ui-longread-bubble"
      style={"top:" + bubble.top + "px;left:" + bubble.left + "px"}
      role="toolbar"
      aria-label={labels.toolbar}
    >
      <Button
        class={btnGhost}
        aria-label={labels.bold}
        pressed={ui.marks.includes("bold")}
        onmousedown={(e: MouseEvent) => e.preventDefault()}
        onclick={() => format("bold")}
      >
        {@render tablerIcon("bold")}
      </Button>
      <Button
        class={btnGhost}
        aria-label={labels.italic}
        pressed={ui.marks.includes("italic")}
        onmousedown={(e: MouseEvent) => e.preventDefault()}
        onclick={() => format("italic")}
      >
        {@render tablerIcon("italic")}
      </Button>
      <Button
        class={btnGhost}
        pressed={ui.marks.includes("link")}
        onmousedown={(e: MouseEvent) => e.preventDefault()}
        onclick={() => openModal("link")}
      >
        {@render tablerIcon("link")}
        {labels.link}
      </Button>
    </Box>
  {/if}

  {#if menuOpen}
    <Box class="ui-longread-command-menu">
      {#if manualMenu}
        <Input
          class={fieldCls}
          placeholder={labels.commandSearch}
          value={search}
          oninput={(e: Event) =>
            (search = (e.currentTarget as HTMLInputElement).value)}
        />
      {/if}
      {#if choices.length}
        <Box class="grid grid-cols-1 gap-1 sm:grid-cols-3">
          {#each choices as command, idx (command.id)}
            <Button
              class={idx === commandIndex
                ? btnBase +
                  " justify-start bg-secondary text-secondary-foreground"
                : btnGhost + " justify-start"}
              onclick={() => addBlock(command.id)}
            >
              {@render tablerIcon(command.icon)}
              {command.label}
            </Button>
          {/each}
        </Box>
      {:else}
        <Text class="text-sm text-muted-foreground">{labels.noCommands}</Text>
      {/if}
      <Text class="text-xs text-muted-foreground">{labels.blockHelp}</Text>
    </Box>
  {/if}

  {#if blockToolsOpen && !readonly && !unsupported}
    <Box class="ui-longread-block-tools">
      <Button class={btnGhost} onpointerdown={drag}>
        {@render tablerIcon("grip")}
        {labels.dragBlock}
      </Button>
      <Button
        class={btnGhost}
        disabled={!ui.canUp}
        onclick={() => move(-1)}
      >
        {@render tablerIcon("arrowUp")}
        {labels.moveBlockUp}
      </Button>
      <Button
        class={btnGhost}
        disabled={!ui.canDown}
        onclick={() => move(1)}
      >
        {@render tablerIcon("arrowDown")}
        {labels.moveBlockDown}
      </Button>
      <Button class={btnGhost} onclick={duplicate}>
        {labels.duplicateBlock}
      </Button>
      <Button
        class={btnGhost + " text-destructive"}
        onclick={removeBlock}
      >
        {labels.deleteBlock}
      </Button>
    </Box>
  {/if}

  {#if outlineOpen}
    <Box
      tag="aside"
      class="border-b border-border bg-muted/40 px-6 py-4"
      aria-label={labels.outline}
    >
      {#if ui.headings.length}
        <Box tag="ul" class="flex flex-col gap-1">
          {#each ui.headings as heading (heading.pos)}
            <Box tag="li">
              <Button
                class={btnGhost + " w-full justify-start"}
                onclick={() => {
                  editor
                    ?.chain()
                    .focus()
                    .setTextSelection(heading.pos + 1)
                    .scrollIntoView()
                    .run();
                }}
              >
                <Text tag="span" class="text-xs text-muted-foreground"
                  >H{heading.level}</Text
                >
                <Text tag="span">{heading.title || labels.paragraph}</Text>
              </Button>
            </Box>
          {/each}
        </Box>
      {:else}
        <Text class="text-sm text-muted-foreground">{labels.emptyOutline}</Text>
      {/if}
    </Box>
  {/if}

  {#if unsupported}
    <Box
      class="flex flex-wrap items-center justify-between gap-4 border-b border-border bg-muted px-6 py-4"
      role="status"
    >
      <Text class="text-sm text-foreground">{labels.unsupported}</Text>
      {#if onOpenMarkdown}
        <Button class={btnOutline} onclick={onOpenMarkdown}>
          {labels.openMarkdown}
        </Button>
      {/if}
    </Box>
  {/if}

  <Box id={id + "-mount"} class="longread-mount" />

  {#if modal}
    <Dialog
      id={id + "-dialog"}
      class="ui-longread-dialog"
      oncancel={(e: Event) => {
        e.preventDefault();
        cancelModal();
      }}
    >
      <Form
        onsubmit={(e: Event) => {
          e.preventDefault();
          submitModal();
        }}
      >
        <Box class="flex flex-col gap-4">
          <Box class="flex items-center justify-between gap-4">
            <Text tag="h2" class="text-lg font-bold">
              {modal === "seo"
                ? labels.seoHeading
                : modal === "image"
                  ? labels.imageHeading
                  : labels.link}
            </Text>
            <Button
              class={btnGhost}
              aria-label={labels.close}
              onclick={cancelModal}
            >
              {@render tablerIcon("close")}
            </Button>
          </Box>

          {#if modal === "seo"}
            <Text class="text-sm text-muted-foreground"
              >{labels.publicationHelp}</Text
            >
            <Box class="rounded-md border border-border bg-muted/50 p-3">
              <Text class="text-xs text-muted-foreground"
                >{labels.searchPreview}</Text
              >
              <Text class="font-bold">{seo.ogTitle || title}</Text>
              <Text class="text-sm text-muted-foreground"
                >{seo.description || labels.emptyDescription}</Text
              >
            </Box>
            <Box class="flex flex-col gap-1.5">
              <Label for={id + "-desc"}>{labels.description}</Label>
              <Textarea
                id={id + "-desc"}
                class={fieldCls}
                value={seo.description}
                oninput={(e: Event) =>
                  (seo = {
                    ...seo,
                    description: (e.currentTarget as HTMLTextAreaElement).value,
                  })}
              />
            </Box>
            <Box class="flex flex-col gap-1.5">
              <Label for={id + "-slug"}>{labels.slug}</Label>
              <Input
                id={id + "-slug"}
                class={fieldCls}
                value={seo.slug}
                oninput={(e: Event) =>
                  (seo = {
                    ...seo,
                    slug: (e.currentTarget as HTMLInputElement).value,
                  })}
              />
            </Box>
            <Box class="flex flex-col gap-1.5">
              <Label for={id + "-canon"}>{labels.canonical}</Label>
              <Input
                id={id + "-canon"}
                class={fieldCls}
                value={seo.canonical}
                oninput={(e: Event) =>
                  (seo = {
                    ...seo,
                    canonical: (e.currentTarget as HTMLInputElement).value,
                  })}
              />
            </Box>
            <Box class="flex flex-col gap-1.5">
              <Label for={id + "-ogt"}>{labels.ogTitle}</Label>
              <Input
                id={id + "-ogt"}
                class={fieldCls}
                value={seo.ogTitle}
                oninput={(e: Event) =>
                  (seo = {
                    ...seo,
                    ogTitle: (e.currentTarget as HTMLInputElement).value,
                  })}
              />
            </Box>
            <Box class="flex flex-col gap-1.5">
              <Label for={id + "-ogi"}>{labels.ogImage}</Label>
              <Input
                id={id + "-ogi"}
                class={fieldCls}
                value={seo.ogImage}
                oninput={(e: Event) =>
                  (seo = {
                    ...seo,
                    ogImage: (e.currentTarget as HTMLInputElement).value,
                  })}
              />
            </Box>
          {:else if modal === "image"}
            <Text class="text-sm text-muted-foreground">{labels.imageHelp}</Text>
            <Box class="flex flex-col gap-1.5">
              <Label for={id + "-src"}>{labels.imageUrl}</Label>
              <Input
                id={id + "-src"}
                class={fieldCls}
                required
                value={image.src}
                oninput={(e: Event) =>
                  (image = {
                    ...image,
                    src: (e.currentTarget as HTMLInputElement).value,
                  })}
              />
            </Box>
            {#if pickImage}
              <Box class="flex flex-col gap-1.5">
                <Button
                  type="button"
                  class={btnOutline}
                  disabled={picking}
                  onclick={chooseImage}
                  data-editory-pick-image
                >
                  {pickImageLabel}
                </Button>
              </Box>
            {/if}
            <Box class="flex flex-col gap-1.5">
              <Label for={id + "-alt"}>{labels.imageAlt}</Label>
              <Input
                id={id + "-alt"}
                class={fieldCls}
                value={image.alt}
                oninput={(e: Event) =>
                  (image = {
                    ...image,
                    alt: (e.currentTarget as HTMLInputElement).value,
                  })}
              />
            </Box>
            <Box class="flex flex-col gap-1.5">
              <Label for={id + "-cap"}>{labels.imageCaption}</Label>
              <Input
                id={id + "-cap"}
                class={fieldCls}
                value={image.caption}
                oninput={(e: Event) =>
                  (image = {
                    ...image,
                    caption: (e.currentTarget as HTMLInputElement).value,
                  })}
              />
            </Box>
            <Box class="flex flex-col gap-1.5">
              <Label for={id + "-credit"}>{labels.imageCredit}</Label>
              <Input
                id={id + "-credit"}
                class={fieldCls}
                value={image.credit}
                oninput={(e: Event) =>
                  (image = {
                    ...image,
                    credit: (e.currentTarget as HTMLInputElement).value,
                  })}
              />
            </Box>
            <Box class="flex flex-col gap-1.5">
              <Label for={id + "-layout"}>{labels.imageLayout}</Label>
              <Select
                id={id + "-layout"}
                class={fieldCls}
                value={image.layout}
                onchange={(e: Event) =>
                  (image = {
                    ...image,
                    layout: (e.currentTarget as HTMLSelectElement)
                      .value as FigureAttrs["layout"],
                  })}
              >
                <SelectOption value="box" selected={image.layout === "box"}
                  >{labels.layoutBox}</SelectOption
                >
                <SelectOption
                  value="container"
                  selected={image.layout === "container"}
                  >{labels.layoutContainer}</SelectOption
                >
                <SelectOption value="full" selected={image.layout === "full"}
                  >{labels.layoutFull}</SelectOption
                >
              </Select>
            </Box>
          {:else}
            {#if selection.from === selection.to}
              <Box class="flex flex-col gap-1.5">
                <Label for={id + "-linktext"}>{labels.linkText}</Label>
                <Input
                  id={id + "-linktext"}
                  class={fieldCls}
                  value={linkText}
                  oninput={(e: Event) =>
                    (linkText = (e.currentTarget as HTMLInputElement).value)}
                />
              </Box>
            {/if}
            <Box class="flex flex-col gap-1.5">
              <Label for={id + "-url"}>{labels.linkURL}</Label>
              <Input
                id={id + "-url"}
                class={fieldCls}
                required
                value={linkURL}
                oninput={(e: Event) =>
                  (linkURL = (e.currentTarget as HTMLInputElement).value)}
              />
            </Box>
          {/if}

          {#if error}
            <Text role="alert" class="text-sm text-destructive">{error}</Text>
          {/if}

          <Box class="flex flex-wrap justify-end gap-2">
            {#if modal === "link" && ui.marks.includes("link")}
              <Button class={btnGhost} onclick={removeLink}>
                {labels.removeLink}
              </Button>
            {/if}
            <Button class={btnGhost} onclick={cancelModal}>
              {labels.cancel}
            </Button>
            <Button type="submit" class={btnPrimary}>
              {modal === "image"
                ? imagePos === null
                  ? labels.insertImage
                  : labels.updateImage
                : labels.apply}
            </Button>
          </Box>
        </Box>
      </Form>
    </Dialog>
  {/if}
</Box>

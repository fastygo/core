// Board card dragging with pointer and keyboard, following the KanbanCard and KanbanColumn design specs.
// Space or Enter picks a card up and drops it again; arrow keys move a picked-up card between
// columns and positions; Escape cancels. A drop into another column calls the stage-move API.
import { api } from "./api";
import { toast } from "./state.svelte";

export type KanbanOptions = {
  dataset: string;
  /** Called after a successful move so the screen can reload its columns. */
  onmoved?: () => void;
};

let stageMovePath: string | null | undefined;

/** Finds the registered stage-move endpoint (/api/modules/<module>/<dataset>/stage-transition) in the OpenAPI document. */
async function findStageMovePath(): Promise<string | null> {
  if (stageMovePath !== undefined) return stageMovePath;
  try {
    const doc = await api<{ paths?: Record<string, unknown> }>("/openapi.json");
    const hit = Object.keys(doc.paths ?? {}).find((p) => /\/api\/modules\/[^/]+\/\{dataset\}\/stage-transition$/.test(p));
    stageMovePath = hit ? hit.replace(/^.*?(?=\/modules\/)/, "") : null;
  } catch {
    stageMovePath = null;
  }
  return stageMovePath;
}

export async function moveStage(dataset: string, recordId: string, toStage: string): Promise<void> {
  const path = await findStageMovePath();
  if (!path) throw new Error("No stage-move endpoint is registered.");
  await api(path.replace("{dataset}", encodeURIComponent(dataset)), { method: "POST", json: { recordId, toStage } });
}

const CARD = ".spec-kanban-card";
const COLUMN = ".spec-kanban-column";

export function kanbanBoard(node: HTMLElement, options: KanbanOptions) {
  let opts = options;
  let picked: HTMLElement | null = null;
  let origin: { parent: Node; next: Node | null; column: HTMLElement | null } | null = null;
  let dragged: HTMLElement | null = null;
  const live = document.createElement("div");
  live.setAttribute("role", "status");
  live.setAttribute("aria-live", "polite");
  live.className = "sr-only";
  node.appendChild(live);

  const announce = (msg: string) => { live.textContent = msg; };
  const columns = () => Array.from(node.querySelectorAll<HTMLElement>(COLUMN));
  const columnOf = (el: Element | null) => el?.closest<HTMLElement>(COLUMN) ?? null;
  const stageOf = (col: HTMLElement | null) => col?.dataset.stage ?? "";
  const titleOf = (card: HTMLElement) => (card.querySelector("a")?.textContent ?? card.textContent ?? "").trim();
  const columnTitle = (col: HTMLElement | null) => (col?.querySelector("h2, h3, [role=heading]")?.textContent ?? stageOf(col)).trim();
  const cardsIn = (col: HTMLElement) => Array.from(col.querySelectorAll<HTMLElement>(CARD));

  function prepare() {
    for (const card of Array.from(node.querySelectorAll<HTMLElement>(CARD))) {
      if (!card.hasAttribute("tabindex")) card.tabIndex = 0;
      if (!card.hasAttribute("draggable")) card.setAttribute("draggable", "true");
    }
  }
  prepare();
  const observer = new MutationObserver(prepare);
  observer.observe(node, { childList: true, subtree: true });

  function clearTargets() {
    for (const c of columns()) c.classList.remove("drop-target");
  }

  function listHost(col: HTMLElement): HTMLElement {
    const first = cardsIn(col)[0];
    if (first?.parentElement) return first.parentElement;
    return col.querySelector<HTMLElement>(".card-body") ?? col;
  }

  function placeBeforeEmpty(col: HTMLElement, card: HTMLElement) {
    const host = listHost(col);
    const empty = Array.from(host.children).find((c) => c !== card && !(c as HTMLElement).matches?.(CARD) && /./.test(c.textContent ?? "") && !(c as HTMLElement).matches("h2, h3, .badge, .row, .skeleton"));
    if (empty) host.insertBefore(card, empty);
    else host.appendChild(card);
  }

  async function commit(card: HTMLElement, fromStage: string) {
    const col = columnOf(card);
    const to = stageOf(col);
    card.classList.remove("dragging");
    card.removeAttribute("aria-grabbed");
    clearTargets();
    if (!to || to === fromStage) return;
    const id = card.dataset.recordId ?? "";
    try {
      await moveStage(opts.dataset, id, to);
      announce(`${titleOf(card)} moved to ${columnTitle(col)}`);
      opts.onmoved?.();
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), true);
      opts.onmoved?.();
    }
  }

  function pickUp(card: HTMLElement) {
    picked = card;
    origin = { parent: card.parentNode!, next: card.nextSibling, column: columnOf(card) };
    card.classList.add("dragging");
    card.setAttribute("aria-grabbed", "true");
    announce(`${titleOf(card)} picked up from ${columnTitle(origin.column)}`);
  }

  function cancel() {
    if (!picked || !origin) return;
    origin.parent.insertBefore(picked, origin.next);
    picked.classList.remove("dragging");
    picked.removeAttribute("aria-grabbed");
    announce(`${titleOf(picked)} move cancelled`);
    picked.focus();
    picked = null;
    origin = null;
  }

  function moveColumn(dir: -1 | 1) {
    if (!picked) return;
    const cols = columns();
    const idx = cols.indexOf(columnOf(picked)!);
    const target = cols[idx + dir];
    if (!target) return;
    placeBeforeEmpty(target, picked);
    picked.focus();
    announce(`${titleOf(picked)} moved to ${columnTitle(target)}`);
  }

  function moveWithin(dir: -1 | 1) {
    if (!picked) return;
    const col = columnOf(picked);
    if (!col) return;
    const cards = cardsIn(col);
    const idx = cards.indexOf(picked);
    const other = cards[idx + dir];
    if (!other) return;
    if (dir < 0) other.parentNode!.insertBefore(picked, other);
    else other.parentNode!.insertBefore(picked, other.nextSibling);
    picked.focus();
  }

  function onKey(e: KeyboardEvent) {
    const card = (e.target as HTMLElement).closest<HTMLElement>(CARD);
    if (!card || !node.contains(card)) return;
    if (e.key === " " || e.key === "Enter") {
      if ((e.target as HTMLElement).closest("a, button") && e.target !== card) return;
      e.preventDefault();
      if (picked === card) {
        const from = stageOf(origin?.column ?? null);
        picked = null;
        const o = origin;
        origin = null;
        void commit(card, stageOf(o?.column ?? null) || from);
      } else if (!picked) {
        pickUp(card);
      }
      return;
    }
    if (!picked || picked !== card) return;
    if (e.key === "Escape") { e.preventDefault(); cancel(); }
    else if (e.key === "ArrowLeft") { e.preventDefault(); moveColumn(-1); }
    else if (e.key === "ArrowRight") { e.preventDefault(); moveColumn(1); }
    else if (e.key === "ArrowUp") { e.preventDefault(); moveWithin(-1); }
    else if (e.key === "ArrowDown") { e.preventDefault(); moveWithin(1); }
  }

  function onDragStart(e: DragEvent) {
    const card = (e.target as HTMLElement).closest<HTMLElement>(CARD);
    if (!card) return;
    dragged = card;
    card.classList.add("dragging");
    e.dataTransfer?.setData("text/plain", card.dataset.recordId ?? "");
    if (e.dataTransfer) e.dataTransfer.effectAllowed = "move";
  }
  function onDragOver(e: DragEvent) {
    const col = columnOf(e.target as HTMLElement);
    if (!col || !dragged) return;
    e.preventDefault();
    clearTargets();
    if (col !== columnOf(dragged)) col.classList.add("drop-target");
  }
  function onDrop(e: DragEvent) {
    const col = columnOf(e.target as HTMLElement);
    if (!col || !dragged) return;
    e.preventDefault();
    const card = dragged;
    dragged = null;
    const from = stageOf(columnOf(card));
    if (col !== columnOf(card)) placeBeforeEmpty(col, card);
    void commit(card, from);
  }
  function onDragEnd() {
    if (dragged) dragged.classList.remove("dragging");
    dragged = null;
    clearTargets();
  }

  node.addEventListener("keydown", onKey);
  node.addEventListener("dragstart", onDragStart);
  node.addEventListener("dragover", onDragOver);
  node.addEventListener("drop", onDrop);
  node.addEventListener("dragend", onDragEnd);
  return {
    update(next: KanbanOptions) { opts = next; },
    destroy() {
      observer.disconnect();
      node.removeEventListener("keydown", onKey);
      node.removeEventListener("dragstart", onDragStart);
      node.removeEventListener("dragover", onDragOver);
      node.removeEventListener("drop", onDrop);
      node.removeEventListener("dragend", onDragEnd);
      live.remove();
    },
  };
}

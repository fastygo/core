import { type Editor, type EditorOptions } from "editory";
export type SvelteEditorOptions = EditorOptions & {
    onReady?: (editor: Editor | null) => void;
};
/** Headless Svelte action: the host owns all surrounding UI. */
export declare function editory(element: HTMLElement, options?: SvelteEditorOptions): {
    update(next: SvelteEditorOptions): void;
    destroy(): void;
};

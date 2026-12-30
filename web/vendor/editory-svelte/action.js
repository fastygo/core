import { createEditor } from "editory";
/** Headless Svelte action: the host owns all surrounding UI. */
export function editory(element, options = {}) {
    let current = options;
    const editor = createEditor({
        ...options,
        element,
        onUpdate: (editor) => current.onUpdate?.(editor),
        onTransaction: (editor) => current.onTransaction?.(editor),
        onKeyDown: (event) => current.onKeyDown?.(event) ?? false,
    });
    current.onReady?.(editor);
    return {
        update(next) {
            const previous = current;
            current = next;
            if (previous.onReady !== next.onReady) {
                previous.onReady?.(null);
                next.onReady?.(editor);
            }
            if (next.content !== undefined && next.content !== editor.getMarkdown())
                editor.setMarkdown(next.content);
            if (next.editable !== undefined)
                editor.setEditable(next.editable);
        },
        destroy() {
            current.onReady?.(null);
            editor.destroy();
        },
    };
}

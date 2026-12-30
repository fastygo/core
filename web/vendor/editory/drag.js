import { NodeSelection, Selection, } from "prosemirror-state";
import { topBlock } from "./blocks.js";
/** Move one top-level block to a document boundary without losing its identity. */
export function moveBlock(state, from, to) {
    const node = state.doc.nodeAt(from);
    if (!node ||
        to < 0 ||
        to > state.doc.content.size ||
        (to >= from && to <= from + node.nodeSize))
        return null;
    const boundaries = new Set([state.doc.content.size]);
    state.doc.forEach((_n, pos) => boundaries.add(pos));
    if (!boundaries.has(from) || !boundaries.has(to))
        return null;
    const tr = state.tr.delete(from, from + node.nodeSize);
    const destination = to > from ? to - node.nodeSize : to;
    tr.insert(destination, node);
    return tr.setSelection(node.isAtom
        ? NodeSelection.create(tr.doc, destination)
        : Selection.near(tr.doc.resolve(destination + 1)));
}
/** Pointer drag works in browsers and WebViews whose native drop events are intercepted. */
export function beginBlockDrag(editor, event) {
    if (event.button !== 0 || !editor.isEditable)
        return () => { };
    const { pos, node } = topBlock(editor.state);
    if (!node)
        return () => { };
    event.preventDefault();
    const initialDoc = editor.state.doc;
    let target = null;
    let highlighted = null;
    const owner = editor.view.dom.ownerDocument;
    const startY = event.clientY;
    function clear() {
        highlighted?.classList.remove("editory-drop-before", "editory-drop-after");
        highlighted = null;
    }
    function cleanup() {
        clear();
        owner.removeEventListener("pointermove", move, true);
        owner.removeEventListener("pointerup", up, true);
        owner.removeEventListener("pointercancel", cancel, true);
        owner.removeEventListener("keydown", key, true);
        unsubscribe();
        unregister();
    }
    function move(e) {
        if (e.pointerId !== event.pointerId || Math.abs(e.clientY - startY) < 4)
            return;
        clear();
        let distance = Infinity;
        target = null;
        editor.state.doc.forEach((n, p) => {
            const el = editor.view.nodeDOM(p);
            if (!el?.getBoundingClientRect)
                return;
            const r = el.getBoundingClientRect();
            for (const [y, boundary, after] of [
                [r.top, p, false],
                [r.bottom, p + n.nodeSize, true],
            ]) {
                const d = Math.abs(e.clientY - y);
                if (d < distance) {
                    clear();
                    distance = d;
                    target = boundary;
                    highlighted = el;
                    el.classList.add(after ? "editory-drop-after" : "editory-drop-before");
                }
            }
        });
        e.preventDefault();
    }
    function up(e) {
        if (e.pointerId !== event.pointerId)
            return;
        const at = target;
        cleanup();
        if (!editor.isDestroyed && editor.state.doc === initialDoc && at !== null) {
            const tr = moveBlock(editor.state, pos, at);
            if (tr)
                editor.view.dispatch(tr.scrollIntoView());
            editor.view.focus();
        }
    }
    function cancel() {
        cleanup();
    }
    function key(e) {
        if (e.key === "Escape") {
            e.preventDefault();
            cleanup();
        }
    }
    const unsubscribe = editor.subscribe(() => {
        if (editor.state.doc !== initialDoc)
            cleanup();
    });
    const unregister = editor.onDestroy(cleanup);
    owner.addEventListener("pointermove", move, true);
    owner.addEventListener("pointerup", up, true);
    owner.addEventListener("pointercancel", cancel, true);
    owner.addEventListener("keydown", key, true);
    return cleanup;
}

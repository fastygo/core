import { Fragment } from "prosemirror-model";
import { NodeSelection, Selection, } from "prosemirror-state";
export function topBlock(state) {
    const s = state.selection;
    const pos = s.$from.depth ? s.$from.before(1) : s.from;
    return { pos, node: state.doc.nodeAt(pos) };
}
export function duplicateBlock(state) {
    const { pos, node } = topBlock(state);
    if (!node)
        return null;
    const tr = state.tr.insert(pos + node.nodeSize, node);
    return tr.setSelection(Selection.near(tr.doc.resolve(pos + node.nodeSize + 1)));
}
export function moveSelectedBlock(state, direction) {
    const { pos, node } = topBlock(state);
    if (!node)
        return null;
    let previous = null;
    state.doc.forEach((_n, p) => {
        if (p < pos)
            previous = p;
    });
    const target = direction === -1 ? previous : pos + node.nodeSize;
    if (target === null || target >= state.doc.content.size)
        return null;
    const other = state.doc.nodeAt(target);
    if (!other)
        return null;
    const begin = Math.min(pos, target), end = Math.max(pos + node.nodeSize, target + other.nodeSize);
    const tr = state.tr.replaceWith(begin, end, Fragment.from(direction === -1 ? [node, other] : [other, node]));
    const destination = direction === -1 ? begin : begin + other.nodeSize;
    if (state.selection instanceof NodeSelection)
        return tr.setSelection(NodeSelection.create(tr.doc, destination));
    const offset = state.selection.from - pos;
    return tr.setSelection(Selection.near(tr.doc.resolve(Math.min(destination + offset, tr.doc.content.size))));
}

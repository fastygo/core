import { Fragment } from "prosemirror-model";
import { Plugin } from "prosemirror-state";
export function assignBlockIDs(doc) {
    const used = new Set();
    function visit(node) {
        if (node.isText)
            return node;
        const children = [];
        node.forEach((child) => children.push(visit(child)));
        let attrs = node.attrs;
        if (node.isBlock && node.type.name !== "doc") {
            let id = attrs.id;
            if (typeof id !== "string" || !id || used.has(id))
                id = crypto.randomUUID();
            used.add(id);
            attrs = { ...attrs, id };
        }
        return node.type.create(attrs, Fragment.from(children), node.marks);
    }
    return visit(doc);
}
export const blockIdentity = new Plugin({
    appendTransaction(transactions, _old, state) {
        if (!transactions.some((tr) => tr.docChanged))
            return null;
        const used = new Set();
        let tr = state.tr;
        state.doc.descendants((node, pos) => {
            if (!node.isBlock)
                return;
            let id = node.attrs.id;
            if (typeof id !== "string" || !id || used.has(id)) {
                id = crypto.randomUUID();
                tr = tr.setNodeMarkup(pos, undefined, { ...node.attrs, id });
            }
            used.add(id);
        });
        return tr.docChanged ? tr : null;
    },
});

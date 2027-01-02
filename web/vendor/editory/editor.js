import { EditorState, TextSelection, NodeSelection, Plugin, } from "prosemirror-state";
import { EditorView, Decoration, DecorationSet } from "prosemirror-view";
import { Slice, Fragment } from "prosemirror-model";
import { baseKeymap, toggleMark, setBlockType, wrapIn, lift, chainCommands, exitCode, } from "prosemirror-commands";
import { history, undo, redo } from "prosemirror-history";
import { keymap } from "prosemirror-keymap";
import { inputRules, wrappingInputRule, InputRule, smartQuotes, emDash, ellipsis, undoInputRule, } from "prosemirror-inputrules";
import { wrapInList, splitListItem, liftListItem, sinkListItem, } from "prosemirror-schema-list";
import { dropCursor } from "prosemirror-dropcursor";
import { gapCursor } from "prosemirror-gapcursor";
import { schema, nodeName, markName } from "./schema.js";
import { parseMarkdown, serializeMarkdown } from "./markdown.js";
import { assignBlockIDs, blockIdentity } from "./identity.js";
import { normalizeFigure } from "./figure-html.js";
import { safeImageURL, safeLinkURL } from "./document-support.js";
export class Editor {
    options;
    view;
    editable;
    listeners = new Set();
    cleanup = new Set();
    original;
    disposed = false;
    silent = false;
    constructor(options = {}) {
        this.options = options;
        this.editable = options.editable ?? true;
        this.original = options.content ?? "";
        const doc = assignBlockIDs(parseMarkdown(this.original));
        const n = schema.nodes, m = schema.marks;
        const rules = inputRules({
            rules: [
                ...smartQuotes,
                emDash,
                ellipsis,
                wrappingInputRule(/^\s*>\s$/, n.blockquote),
                wrappingInputRule(/^\s*([-+*])\s$/, n.bullet_list),
                wrappingInputRule(/^(\d+)\.\s$/, n.ordered_list, (match) => ({
                    order: +match[1],
                })),
                new InputRule(/^(#{1,6})\s$/, (state, match, start, end) => state.tr.delete(start, end).setBlockType(start, start, n.heading, {
                    id: state.selection.$from.parent.attrs.id,
                    level: match[1].length,
                })),
                new InputRule(/^```([\w-]+)?\s$/, (state, match, start, end) => state.tr.delete(start, end).setBlockType(start, start, n.code_block, {
                    id: state.selection.$from.parent.attrs.id,
                    params: match[1] || "",
                })),
            ],
        });
        const placeholder = new Plugin({
            props: {
                decorations: (state) => !this.editable
                    ? null
                    : DecorationSet.create(state.doc, state.doc.childCount === 1 &&
                        state.doc.firstChild?.type === n.paragraph &&
                        state.doc.firstChild.content.size === 0
                        ? [
                            Decoration.node(0, state.doc.firstChild.nodeSize, {
                                class: "is-empty",
                                "data-placeholder": options.placeholder || "",
                            }),
                        ]
                        : []),
            },
        });
        this.view = new EditorView(options.element ?? null, {
            state: EditorState.create({
                schema,
                doc,
                plugins: [
                    blockIdentity,
                    history(),
                    rules,
                    keymap({
                        "Mod-z": undo,
                        "Mod-y": redo,
                        "Mod-Shift-z": redo,
                        "Mod-b": toggleMark(m.strong),
                        "Mod-i": toggleMark(m.em),
                        "Mod-Shift-x": toggleMark(m.strike),
                        "Mod-`": toggleMark(m.code),
                        Enter: splitListItem(n.list_item),
                        Tab: sinkListItem(n.list_item),
                        "Shift-Tab": liftListItem(n.list_item),
                        Backspace: undoInputRule,
                        "Mod-Enter": chainCommands(exitCode, (s, d) => {
                            if (d)
                                d(s.tr
                                    .replaceSelectionWith(n.paragraph.create())
                                    .scrollIntoView());
                            return true;
                        }),
                    }),
                    keymap(baseKeymap),
                    dropCursor(),
                    gapCursor(),
                    placeholder,
                    ...(options.plugins ?? []),
                ],
            }),
            editable: () => this.editable,
            attributes: {
                class: "longread-prose",
                role: "textbox",
                "aria-multiline": "true",
                "aria-label": options.editorLabel || "Editor",
            },
            handleKeyDown: (v, e) => e.isComposing || v.composing
                ? false
                : (options.onKeyDown?.(e) ?? false),
            dispatchTransaction: (tr) => this.dispatch(tr),
            transformPasted: (slice) => new Slice(Fragment.from(assignBlockIDs(schema.nodes.doc.create(null, slice.content))
                .content), slice.openStart, slice.openEnd),
        });
    }
    get state() {
        return this.view.state;
    }
    get isDestroyed() {
        return this.disposed;
    }
    get isEditable() {
        return this.editable;
    }
    dispatch(tr) {
        if (this.disposed)
            return;
        const result = this.state.applyTransaction(tr);
        this.view.updateState(result.state);
        const changed = result.transactions.some((t) => t.docChanged);
        if (changed)
            this.original = null;
        this.options.onTransaction?.(this);
        for (const fn of this.listeners)
            fn(this);
        if (changed && !this.silent)
            this.options.onUpdate?.(this);
    }
    subscribe(fn) {
        this.listeners.add(fn);
        return () => {
            this.listeners.delete(fn);
        };
    }
    getMarkdown() {
        return this.original ?? serializeMarkdown(this.state.doc);
    }
    getJSON() {
        return this.state.doc.toJSON();
    }
    setJSON(json, emitUpdate = false) {
        const doc = schema.nodeFromJSON(json);
        doc.check();
        this.silent = !emitUpdate;
        try {
            this.view.dispatch(this.state.tr.replaceWith(0, this.state.doc.content.size, assignBlockIDs(doc).content));
        }
        finally {
            this.silent = false;
        }
    }
    setMarkdown(source, emitUpdate = false) {
        const doc = assignBlockIDs(parseMarkdown(source));
        this.silent = !emitUpdate;
        try {
            this.view.dispatch(this.state.tr.replaceWith(0, this.state.doc.content.size, doc.content));
            this.original = source;
        }
        finally {
            this.silent = false;
        }
    }
    setEditable(editable, _emit = false) {
        this.editable = editable;
        this.view.setProps({ editable: () => this.editable });
    }
    onDestroy(fn) {
        this.cleanup.add(fn);
        return () => {
            this.cleanup.delete(fn);
        };
    }
    destroy() {
        if (this.disposed)
            return;
        this.disposed = true;
        for (const fn of this.cleanup)
            fn();
        this.cleanup.clear();
        this.listeners.clear();
        this.view.destroy();
    }
    isActive(name, attrs = {}) {
        const mark = schema.marks[markName(name)];
        const { from, to, $from } = this.state.selection;
        if (mark)
            return from === to
                ? !!mark.isInSet(this.state.storedMarks || $from.marks())
                : this.state.doc.rangeHasMark(from, to, mark);
        const type = schema.nodes[nodeName(name)];
        let found = false;
        const matches = (node) => node.type === type &&
            Object.entries(attrs).every(([k, v]) => node.attrs[k] === v);
        for (let d = $from.depth; d > 0; d--)
            if (matches($from.node(d)))
                found = true;
        if (this.state.selection instanceof NodeSelection)
            found ||= matches(this.state.selection.node);
        return found;
    }
    getAttributes(name) {
        const mark = schema.marks[markName(name)];
        if (mark) {
            const { $from, from, to } = this.state.selection;
            let found = mark.isInSet(this.state.storedMarks || $from.marks());
            if (!found)
                this.state.doc.nodesBetween(from, to, (node) => {
                    found ||= mark.isInSet(node.marks);
                });
            return found?.attrs || {};
        }
        return this.state.selection.$from.parent.attrs;
    }
    can() {
        return {
            undo: () => this.editable && undo(this.state),
            redo: () => this.editable && redo(this.state),
        };
    }
    chain() {
        return new EditorChain(this);
    }
    get commands() {
        return {
            focus: () => {
                this.view.focus();
                return true;
            },
            deleteRange: (range) => this.chain().deleteRange(range).run(),
            setContent: (value, options) => {
                this.setMarkdown(value, options?.emitUpdate ?? false);
                return true;
            },
        };
    }
}
/** Atomic command chain. No framework or external rich-text editor runtime participates. */
export class EditorChain {
    editor;
    tr;
    focusRequested = false;
    valid = true;
    historical = null;
    constructor(editor) {
        this.editor = editor;
        this.tr = editor.state.tr;
    }
    state() {
        const original = this.editor.state, tr = this.tr;
        return Object.create(original, {
            doc: { value: tr.doc },
            selection: { value: tr.selection },
            storedMarks: { value: tr.storedMarks },
            tr: { get: () => tr },
        });
    }
    command(command) {
        this.valid =
            command(this.state(), (tr) => {
                this.tr = tr;
            }, this.editor.view) && this.valid;
        return this;
    }
    focus() {
        this.focusRequested = true;
        return this;
    }
    scrollIntoView() {
        this.tr.scrollIntoView();
        return this;
    }
    clearNodes() {
        // Unwrap list items and quotes before selecting a plain text block.
        for (let i = 0; i < 20 && this.tr.selection.$from.depth > 1; i++) {
            const state = this.state();
            let changed = false;
            const command = liftListItem(schema.nodes.list_item);
            if (command(state, (tr) => {
                this.tr = tr;
                changed = true;
            }))
                continue;
            if (!lift(state, (tr) => {
                this.tr = tr;
                changed = true;
            }) ||
                !changed)
                break;
        }
        return this;
    }
    setParagraph() {
        return this.textblock("paragraph");
    }
    setHeading(attrs) {
        return this.textblock("heading", attrs);
    }
    toggleCodeBlock() {
        return this.textblock(this.editor.isActive("codeBlock") ? "paragraph" : "code_block");
    }
    textblock(name, attrs = {}) {
        const ids = [];
        this.tr.doc.nodesBetween(this.tr.selection.from, this.tr.selection.to, (node, pos) => {
            if (node.isTextblock)
                ids.push({ pos, id: node.attrs.id });
        });
        const before = this.tr.mapping.maps.length;
        this.command(setBlockType(schema.nodes[name], attrs));
        for (const saved of ids) {
            const pos = this.tr.mapping.slice(before).map(saved.pos), node = this.tr.doc.nodeAt(pos);
            if (node?.isTextblock)
                this.tr.setNodeMarkup(pos, undefined, { ...node.attrs, id: saved.id });
        }
        return this;
    }
    toggleBlockquote() {
        return this.command(this.editor.isActive("blockquote")
            ? lift
            : wrapIn(schema.nodes.blockquote));
    }
    toggleBulletList() {
        return this.list("bullet_list");
    }
    toggleOrderedList() {
        return this.list("ordered_list");
    }
    list(name) {
        const $from = this.tr.selection.$from;
        for (let d = $from.depth; d > 0; d--) {
            const node = $from.node(d);
            if (node.type === schema.nodes.bullet_list ||
                node.type === schema.nodes.ordered_list) {
                if (node.type === schema.nodes[name])
                    return this.command(liftListItem(schema.nodes.list_item));
                this.tr.setNodeMarkup($from.before(d), schema.nodes[name], {
                    id: node.attrs.id,
                });
                return this;
            }
        }
        return this.command(wrapInList(schema.nodes[name]));
    }
    toggleMark(name) {
        const mark = schema.marks[markName(name)];
        if (mark)
            this.command(toggleMark(mark));
        return this;
    }
    setTextSelection(value) {
        const from = typeof value === "number" ? value : value.from, to = typeof value === "number" ? value : value.to;
        this.tr.setSelection(TextSelection.create(this.tr.doc, Math.min(from, this.tr.doc.content.size), Math.min(to, this.tr.doc.content.size)));
        return this;
    }
    setNodeSelection(pos) {
        this.tr.setSelection(NodeSelection.create(this.tr.doc, pos));
        return this;
    }
    deleteRange(range) {
        this.tr.delete(range.from, range.to);
        return this;
    }
    node(value) {
        if (value.type === "text")
            return schema.text(value.text, (value.marks || []).map((m) => schema.marks[markName(m.type)].create(m.attrs)));
        return schema.nodeFromJSON({
            ...value,
            type: nodeName(value.type),
            content: value.content?.map((v) => this.node(v).toJSON()),
        });
    }
    insertContent(value, _options) {
        if (typeof value === "string") {
            const doc = parseMarkdown(value);
            this.tr.replaceSelection(new Slice(doc.content, 0, 0));
        }
        else
            this.tr.replaceSelectionWith(this.node(value), false);
        return this;
    }
    insertContentAt(pos, value) {
        this.tr.insert(pos, this.node(value));
        return this;
    }
    setHorizontalRule() {
        this.tr.replaceSelectionWith(schema.nodes.horizontal_rule.create());
        return this;
    }
    insertFigureImage(attrs) {
        if (!safeImageURL(attrs.src)) {
            this.valid = false;
            return this;
        }
        this.tr.replaceSelectionWith(schema.nodes.figureImage.create(normalizeFigure(attrs)));
        return this;
    }
    updateFigureImage(attrs) {
        if (!safeImageURL(attrs.src) ||
            !(this.tr.selection instanceof NodeSelection) ||
            this.tr.selection.node.type !== schema.nodes.figureImage) {
            this.valid = false;
            return this;
        }
        this.tr.setNodeMarkup(this.tr.selection.from, undefined, {
            ...this.tr.selection.node.attrs,
            ...normalizeFigure(attrs),
        });
        return this;
    }
    extendMarkRange(name) {
        const type = schema.marks[markName(name)], { $from } = this.tr.selection;
        if (!type)
            return this;
        const parent = $from.parent;
        const children = [];
        parent.forEach((node, pos) => children.push({ node, pos }));
        let index = children.findIndex(({ node, pos }) => pos <= $from.parentOffset &&
            pos + node.nodeSize >= $from.parentOffset &&
            type.isInSet(node.marks));
        if (index < 0)
            return this;
        const mark = type.isInSet(children[index].node.marks);
        let first = index, last = index;
        while (first > 0 && mark.isInSet(children[first - 1].node.marks))
            first--;
        while (last + 1 < children.length &&
            mark.isInSet(children[last + 1].node.marks))
            last++;
        const from = $from.start() + children[first].pos, to = $from.start() + children[last].pos + children[last].node.nodeSize;
        this.tr.setSelection(TextSelection.create(this.tr.doc, from, to));
        return this;
    }
    setLink(attrs) {
        if (!safeLinkURL(attrs.href)) {
            this.valid = false;
            return this;
        }
        this.tr.addMark(this.tr.selection.from, this.tr.selection.to, schema.marks.link.create(attrs));
        return this;
    }
    unsetLink() {
        this.tr.removeMark(this.tr.selection.from, this.tr.selection.to, schema.marks.link);
        return this;
    }
    undo() {
        this.historical = undo;
        return this;
    }
    redo() {
        this.historical = redo;
        return this;
    }
    run() {
        if (!this.valid)
            return false;
        if (!this.editor.isEditable && this.tr.docChanged)
            return false;
        if (this.historical) {
            if (!this.editor.isEditable)
                return false;
            this.historical(this.editor.state, this.editor.view.dispatch, this.editor.view);
        }
        else
            this.editor.view.dispatch(this.tr);
        if (this.focusRequested)
            this.editor.view.focus();
        return true;
    }
}
export function createEditor(options = {}) {
    return new Editor(options);
}
export const createLongreadEditor = createEditor;
export function editorMarkdown(editor) {
    return editor.getMarkdown();
}

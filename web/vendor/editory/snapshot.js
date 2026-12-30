import { NodeSelection } from "prosemirror-state";
import { moveSelectedBlock } from "./blocks.js";
export const EMPTY_SNAPSHOT = {
    selected: false,
    figure: false,
    block: "paragraph",
    slash: null,
    headings: [],
    canUndo: false,
    canRedo: false,
    canUp: false,
    canDown: false,
    marks: [],
};
/** Compute a framework-agnostic reactive snapshot of the editor state. */
export function getEditorSnapshot(editor) {
    if (!editor)
        return EMPTY_SNAPSHOT;
    const s = editor.state.selection;
    const cursor = s.$from;
    const slash = cursor.parent.type.name === "paragraph" &&
        s.empty &&
        /^\/[^\n]{0,40}$/.test(cursor.parent.textContent)
        ? cursor.parent.textContent.slice(1)
        : null;
    const headings = [];
    editor.state.doc.descendants((node, pos) => {
        if (node.type.name === "heading") {
            headings.push({
                title: node.textContent,
                pos,
                level: node.attrs.level,
            });
        }
    });
    const block = editor.isActive("heading", { level: 2 })
        ? "heading2"
        : editor.isActive("heading", { level: 3 })
            ? "heading3"
            : editor.isActive("bulletList")
                ? "bulletList"
                : editor.isActive("orderedList")
                    ? "orderedList"
                    : editor.isActive("blockquote")
                        ? "blockquote"
                        : editor.isActive("codeBlock")
                            ? "codeBlock"
                            : "paragraph";
    return {
        selected: !s.empty && !(s instanceof NodeSelection),
        figure: editor.isActive("figureImage"),
        block,
        slash,
        headings,
        canUndo: editor.can().undo(),
        canRedo: editor.can().redo(),
        canUp: !!moveSelectedBlock(editor.state, -1),
        canDown: !!moveSelectedBlock(editor.state, 1),
        marks: ["bold", "italic", "strike", "link"].filter((mark) => editor.isActive(mark)),
    };
}
/** Standard block-menu commands paired with Tabler Filled icon names. */
export function getEditorCommands(labels) {
    return [
        { id: "paragraph", label: labels.paragraph, icon: "paragraph" },
        { id: "heading2", label: labels.heading2, icon: "heading2" },
        { id: "heading3", label: labels.heading3, icon: "heading3" },
        { id: "bulletList", label: labels.bulletList, icon: "bulletList" },
        { id: "orderedList", label: labels.orderedList, icon: "orderedList" },
        { id: "blockquote", label: labels.quote, icon: "quote" },
        { id: "codeBlock", label: labels.codeBlock, icon: "codeBlock" },
        { id: "horizontalRule", label: labels.divider, icon: "divider" },
        { id: "image", label: labels.imageHeading, icon: "image" },
    ];
}
/** Execute a standard block-level command on the editor instance. */
export function applyBlockCommand(editor, commandId) {
    const chain = editor.chain().focus();
    switch (commandId) {
        case "paragraph":
            return chain.clearNodes().setParagraph().run();
        case "heading2":
            return chain.clearNodes().setHeading({ level: 2 }).run();
        case "heading3":
            return chain.clearNodes().setHeading({ level: 3 }).run();
        case "bulletList":
            return chain.toggleBulletList().run();
        case "orderedList":
            return chain.toggleOrderedList().run();
        case "blockquote":
            return chain.toggleBlockquote().run();
        case "codeBlock":
            return chain.toggleCodeBlock().run();
        case "horizontalRule":
            return chain.setHorizontalRule().run();
        default:
            return false;
    }
}

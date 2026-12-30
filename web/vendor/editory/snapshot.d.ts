import type { Editor } from "./editor.js";
import type { EditorIconName } from "./icons.js";
import type { EditorLabels } from "./labels.js";
export type EditorHeading = {
    title: string;
    pos: number;
    level: number;
};
export type EditorCommand = {
    id: "paragraph" | "heading2" | "heading3" | "bulletList" | "orderedList" | "blockquote" | "codeBlock" | "horizontalRule" | "image";
    label: string;
    icon: EditorIconName;
};
export type EditorSnapshot = {
    selected: boolean;
    figure: boolean;
    block: string;
    slash: string | null;
    headings: EditorHeading[];
    canUndo: boolean;
    canRedo: boolean;
    canUp: boolean;
    canDown: boolean;
    marks: string[];
};
export declare const EMPTY_SNAPSHOT: EditorSnapshot;
/** Compute a framework-agnostic reactive snapshot of the editor state. */
export declare function getEditorSnapshot(editor: Editor | null): EditorSnapshot;
/** Standard block-menu commands paired with Tabler Filled icon names. */
export declare function getEditorCommands(labels: EditorLabels): EditorCommand[];
/** Execute a standard block-level command on the editor instance. */
export declare function applyBlockCommand(editor: Editor, commandId: string): boolean;

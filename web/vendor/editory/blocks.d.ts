import { type EditorState, type Transaction } from "prosemirror-state";
export declare function topBlock(state: EditorState): {
    pos: number;
    node: import("prosemirror-model").Node | null;
};
export declare function duplicateBlock(state: EditorState): Transaction | null;
export declare function moveSelectedBlock(state: EditorState, direction: -1 | 1): Transaction | null;

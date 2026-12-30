import { type EditorState, type Transaction } from "prosemirror-state";
import type { Editor } from "./editor.js";
/** Move one top-level block to a document boundary without losing its identity. */
export declare function moveBlock(state: EditorState, from: number, to: number): Transaction | null;
/** Pointer drag works in browsers and WebViews whose native drop events are intercepted. */
export declare function beginBlockDrag(editor: Editor, event: PointerEvent): () => void;

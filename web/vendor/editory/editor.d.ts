import { EditorState, Plugin } from "prosemirror-state";
import { EditorView } from "prosemirror-view";
import { type FigureAttrs } from "./figure-html.js";
export type EditorOptions = {
    element?: HTMLElement | null;
    content?: string;
    placeholder?: string;
    editorLabel?: string;
    editable?: boolean;
    plugins?: Plugin[];
    onKeyDown?: (event: KeyboardEvent) => boolean;
    onTransaction?: (editor: Editor) => void;
    onUpdate?: (editor: Editor) => void;
};
export type CreateLongreadEditorOptions = EditorOptions;
export declare class Editor {
    private options;
    readonly view: EditorView;
    private editable;
    private listeners;
    private cleanup;
    private original;
    private disposed;
    private silent;
    constructor(options?: EditorOptions);
    get state(): EditorState;
    get isDestroyed(): boolean;
    get isEditable(): boolean;
    private dispatch;
    subscribe(fn: (editor: Editor) => void): () => void;
    getMarkdown(): string;
    getJSON(): any;
    setJSON(json: Record<string, unknown>, emitUpdate?: boolean): void;
    setMarkdown(source: string, emitUpdate?: boolean): void;
    setEditable(editable: boolean, _emit?: boolean): void;
    onDestroy(fn: () => void): () => void;
    destroy(): void;
    isActive(name: string, attrs?: Record<string, unknown>): boolean;
    getAttributes(name: string): Record<string, any>;
    can(): {
        undo: () => boolean;
        redo: () => boolean;
    };
    chain(): EditorChain;
    get commands(): {
        focus: () => boolean;
        deleteRange: (range: {
            from: number;
            to: number;
        }) => boolean;
        setContent: (value: string, options?: {
            emitUpdate?: boolean;
            contentType?: string;
        }) => boolean;
    };
}
/** Atomic command chain. No framework or external rich-text editor runtime participates. */
export declare class EditorChain {
    private editor;
    private tr;
    private focusRequested;
    private valid;
    private historical;
    constructor(editor: Editor);
    private state;
    private command;
    focus(): this;
    scrollIntoView(): this;
    clearNodes(): this;
    setParagraph(): this;
    setHeading(attrs: {
        level: number;
    }): this;
    toggleCodeBlock(): this;
    private textblock;
    toggleBlockquote(): this;
    toggleBulletList(): this;
    toggleOrderedList(): this;
    private list;
    toggleMark(name: string): this;
    setTextSelection(value: number | {
        from: number;
        to: number;
    }): this;
    setNodeSelection(pos: number): this;
    deleteRange(range: {
        from: number;
        to: number;
    }): this;
    private node;
    insertContent(value: string | object, _options?: object): this;
    insertContentAt(pos: number, value: object): this;
    setHorizontalRule(): this;
    insertFigureImage(attrs: FigureAttrs): this;
    updateFigureImage(attrs: FigureAttrs): this;
    extendMarkRange(name: string): this;
    setLink(attrs: {
        href: string;
    }): this;
    unsetLink(): this;
    undo(): this;
    redo(): this;
    run(): boolean;
}
export declare function createEditor(options?: EditorOptions): Editor;
export declare const createLongreadEditor: typeof createEditor;
export declare function editorMarkdown(editor: Editor): string;

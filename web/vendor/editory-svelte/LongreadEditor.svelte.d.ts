import { type EditorLabels } from "editory";
import "./longread.css";
type $$ComponentProps = {
    markdown?: string;
    labels?: Partial<EditorLabels>;
    onMarkdown: (s: string) => void;
    readonly?: boolean;
    title?: string;
    onOpenMarkdown?: () => void;
    onLocalLink?: (href: string) => void;
    onInsertReady?: (insert: ((s: string) => void) | null) => void;
    /** Optional host media picker. Resolves to an image URL and alt text, or null when cancelled. */
    pickImage?: () => Promise<{
        src: string;
        alt?: string;
    } | null>;
    pickImageLabel?: string;
};
declare const LongreadEditor: import("svelte").Component<$$ComponentProps, {}, "">;
type LongreadEditor = ReturnType<typeof LongreadEditor>;
export default LongreadEditor;

/** Textarea renders a native textarea; Value is the initial content. */
export type TextareaBaseProps = {
    value?: string;
    required?: boolean;
    disabled?: boolean;
    readOnly?: boolean;
};
export type TextareaClassesInput = {
    className?: string;
};
/** Compose Textarea classes without rendering — the cross-runtime `asChild` substitute. */
export declare function textareaClasses(input?: TextareaClassesInput): string;

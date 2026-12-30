export type TextareaProps = {
    value?: string;
    required?: boolean;
    disabled?: boolean;
    readOnly?: boolean;
    class?: string;
    [key: string]: unknown;
};
declare const Textarea: import("svelte").Component<TextareaProps, {}, "">;
type Textarea = ReturnType<typeof Textarea>;
export default Textarea;

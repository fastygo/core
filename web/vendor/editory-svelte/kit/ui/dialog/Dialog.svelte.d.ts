import type { Snippet } from "svelte";
export type DialogProps = {
    open?: boolean;
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Dialog: import("svelte").Component<DialogProps, {}, "">;
type Dialog = ReturnType<typeof Dialog>;
export default Dialog;

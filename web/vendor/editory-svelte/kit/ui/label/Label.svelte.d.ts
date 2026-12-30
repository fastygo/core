import type { Snippet } from "svelte";
export type LabelProps = {
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Label: import("svelte").Component<LabelProps, {}, "">;
type Label = ReturnType<typeof Label>;
export default Label;

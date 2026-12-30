import type { Snippet } from "svelte";
export type FormProps = {
    method?: "get" | "post" | "dialog";
    novalidate?: boolean;
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Form: import("svelte").Component<FormProps, {}, "">;
type Form = ReturnType<typeof Form>;
export default Form;

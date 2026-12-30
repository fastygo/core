import type { Snippet } from "svelte";
export type SwitchProps = {
    checked?: boolean;
    disabled?: boolean;
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Switch: import("svelte").Component<SwitchProps, {}, "">;
type Switch = ReturnType<typeof Switch>;
export default Switch;

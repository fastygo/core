import type { Snippet } from "svelte";
export type SelectOptGroupProps = {
    disabled?: boolean;
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const SelectOptGroup: import("svelte").Component<SelectOptGroupProps, {}, "">;
type SelectOptGroup = ReturnType<typeof SelectOptGroup>;
export default SelectOptGroup;

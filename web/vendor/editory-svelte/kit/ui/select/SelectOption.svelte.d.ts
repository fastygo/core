import type { Snippet } from "svelte";
export type SelectOptionProps = {
    selected?: boolean;
    disabled?: boolean;
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const SelectOption: import("svelte").Component<SelectOptionProps, {}, "">;
type SelectOption = ReturnType<typeof SelectOption>;
export default SelectOption;

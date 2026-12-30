import type { Snippet } from "svelte";
import type { SelectOptionItem } from "./select.shared";
export type SelectProps = {
    value?: string;
    multiple?: boolean;
    required?: boolean;
    disabled?: boolean;
    options?: SelectOptionItem[];
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Select: import("svelte").Component<SelectProps, {}, "">;
type Select = ReturnType<typeof Select>;
export default Select;

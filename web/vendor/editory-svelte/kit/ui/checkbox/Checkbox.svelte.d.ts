export type CheckboxProps = {
    checked?: boolean;
    required?: boolean;
    disabled?: boolean;
    class?: string;
    [key: string]: unknown;
};
declare const Checkbox: import("svelte").Component<CheckboxProps, {}, "">;
type Checkbox = ReturnType<typeof Checkbox>;
export default Checkbox;

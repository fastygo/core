export type RadioProps = {
    checked?: boolean;
    required?: boolean;
    disabled?: boolean;
    class?: string;
    [key: string]: unknown;
};
declare const Radio: import("svelte").Component<RadioProps, {}, "">;
type Radio = ReturnType<typeof Radio>;
export default Radio;

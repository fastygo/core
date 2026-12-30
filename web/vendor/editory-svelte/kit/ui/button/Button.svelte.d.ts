import type { Snippet } from "svelte";
export type ButtonProps = {
    type?: "button" | "submit" | "reset";
    href?: string;
    disabled?: boolean;
    pressed?: boolean;
    expanded?: boolean;
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Button: import("svelte").Component<ButtonProps, {}, "">;
type Button = ReturnType<typeof Button>;
export default Button;

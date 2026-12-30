/** Button renders a button element, or an anchor when Href is set. */
export type ButtonBaseProps = {
    type?: "button" | "submit" | "reset";
    href?: string;
    disabled?: boolean;
    pressed?: boolean;
    expanded?: boolean;
};
export type ButtonClassesInput = {
    className?: string;
};
/** Compose Button classes without rendering — the cross-runtime `asChild` substitute. */
export declare function buttonClasses(input?: ButtonClassesInput): string;

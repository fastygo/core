/** Radio renders input[type=radio]. */
export type RadioBaseProps = {
    checked?: boolean;
    required?: boolean;
    disabled?: boolean;
};
export type RadioClassesInput = {
    className?: string;
};
/** Compose Radio classes without rendering — the cross-runtime `asChild` substitute. */
export declare function radioClasses(input?: RadioClassesInput): string;

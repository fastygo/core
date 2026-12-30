/** Checkbox renders input[type=checkbox]. */
export type CheckboxBaseProps = {
    checked?: boolean;
    required?: boolean;
    disabled?: boolean;
};
export type CheckboxClassesInput = {
    className?: string;
};
/** Compose Checkbox classes without rendering — the cross-runtime `asChild` substitute. */
export declare function checkboxClasses(input?: CheckboxClassesInput): string;

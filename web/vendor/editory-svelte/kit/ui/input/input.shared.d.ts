/** Input renders a native input element (default type text). */
export type InputBaseProps = {
    type?: "text" | "email" | "password" | "search" | "tel" | "url" | "number" | "range" | "date" | "datetime-local" | "month" | "week" | "time" | "color" | "file" | "hidden";
    required?: boolean;
    disabled?: boolean;
    readOnly?: boolean;
};
export type InputClassesInput = {
    className?: string;
};
/** Compose Input classes without rendering — the cross-runtime `asChild` substitute. */
export declare function inputClasses(input?: InputClassesInput): string;

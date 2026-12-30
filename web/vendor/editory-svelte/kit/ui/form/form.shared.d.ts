/** Form renders a native form element; method is whitelisted (get|post|dialog). */
export type FormBaseProps = {
    method?: "get" | "post" | "dialog";
    noValidate?: boolean;
};
export type FormClassesInput = {
    className?: string;
};
/** Compose Form classes without rendering — the cross-runtime `asChild` substitute. */
export declare function formClasses(input?: FormClassesInput): string;

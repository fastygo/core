/** Progress renders a native progress element; children are the fallback text. */
export type ProgressBaseProps = {};
export type ProgressClassesInput = {
    className?: string;
};
/** Compose Progress classes without rendering — the cross-runtime `asChild` substitute. */
export declare function progressClasses(input?: ProgressClassesInput): string;

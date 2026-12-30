/** Label renders a native label element. */
export type LabelBaseProps = {};
export type LabelClassesInput = {
    className?: string;
};
/** Compose Label classes without rendering — the cross-runtime `asChild` substitute. */
export declare function labelClasses(input?: LabelClassesInput): string;

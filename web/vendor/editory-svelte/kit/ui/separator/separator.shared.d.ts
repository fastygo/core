/** Separator renders a void hr; no children. */
export type SeparatorBaseProps = {
    orientation?: "horizontal" | "vertical";
    decorative?: boolean;
};
export type SeparatorClassesInput = {
    className?: string;
};
/** Compose Separator classes without rendering — the cross-runtime `asChild` substitute. */
export declare function separatorClasses(input?: SeparatorClassesInput): string;

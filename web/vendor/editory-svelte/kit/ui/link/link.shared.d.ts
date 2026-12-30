/** Link renders an anchor; External opens a new tab with rel=noopener noreferrer. */
export type LinkBaseProps = {
    target?: string;
    rel?: string;
    external?: boolean;
};
export type LinkClassesInput = {
    className?: string;
};
/** Compose Link classes without rendering — the cross-runtime `asChild` substitute. */
export declare function linkClasses(input?: LinkClassesInput): string;

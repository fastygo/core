/** Dialog renders a native dialog element. */
export type DialogBaseProps = {
    open?: boolean;
};
export type DialogClassesInput = {
    className?: string;
};
/** Compose Dialog classes without rendering — the cross-runtime `asChild` substitute. */
export declare function dialogClasses(input?: DialogClassesInput): string;

/** Disclosure renders a native details element. */
export type DisclosureBaseProps = {
    open?: boolean;
};
export type DisclosureClassesInput = {
    className?: string;
};
/** Compose Disclosure classes without rendering — the cross-runtime `asChild` substitute. */
export declare function disclosureClasses(input?: DisclosureClassesInput): string;
/** Summary renders the native summary (the disclosure trigger). */
export type SummaryBaseProps = {};
export type SummaryClassesInput = {
    className?: string;
};
/** Compose Summary classes without rendering — the cross-runtime `asChild` substitute. */
export declare function summaryClasses(input?: SummaryClassesInput): string;

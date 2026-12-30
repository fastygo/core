/** Box renders the requested structural HTML element (default div). */
export type BoxBaseProps = {
    tag?: "div" | "section" | "article" | "aside" | "header" | "footer" | "main" | "nav" | "figure" | "search" | "ul" | "ol" | "li" | "dl" | "dt" | "dd" | "fieldset" | "table" | "thead" | "tbody" | "tfoot" | "tr" | "th" | "td" | "caption" | "colgroup" | "col";
};
export type BoxClassesInput = {
    className?: string;
};
/** Compose Box classes without rendering — the cross-runtime `asChild` substitute. */
export declare function boxClasses(input?: BoxClassesInput): string;

import type { Snippet } from "svelte";
export type BoxProps = {
    tag?: "div" | "section" | "article" | "aside" | "header" | "footer" | "main" | "nav" | "figure" | "search" | "ul" | "ol" | "li" | "dl" | "dt" | "dd" | "fieldset" | "table" | "thead" | "tbody" | "tfoot" | "tr" | "th" | "td" | "caption" | "colgroup" | "col";
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Box: import("svelte").Component<BoxProps, {}, "">;
type Box = ReturnType<typeof Box>;
export default Box;

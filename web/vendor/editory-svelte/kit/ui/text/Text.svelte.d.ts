import type { Snippet } from "svelte";
export type TextProps = {
    tag?: "p" | "span" | "h1" | "h2" | "h3" | "h4" | "h5" | "h6" | "blockquote" | "figcaption" | "pre" | "code" | "small" | "strong" | "em" | "time" | "legend" | "del" | "ins";
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Text: import("svelte").Component<TextProps, {}, "">;
type Text = ReturnType<typeof Text>;
export default Text;

import type { Snippet } from "svelte";
export type LinkProps = {
    target?: string;
    rel?: string;
    external?: boolean;
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Link: import("svelte").Component<LinkProps, {}, "">;
type Link = ReturnType<typeof Link>;
export default Link;

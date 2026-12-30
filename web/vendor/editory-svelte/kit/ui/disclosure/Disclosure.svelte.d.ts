import type { Snippet } from "svelte";
export type DisclosureProps = {
    open?: boolean;
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Disclosure: import("svelte").Component<DisclosureProps, {}, "">;
type Disclosure = ReturnType<typeof Disclosure>;
export default Disclosure;

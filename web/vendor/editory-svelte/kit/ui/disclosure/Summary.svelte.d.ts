import type { Snippet } from "svelte";
export type SummaryProps = {
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Summary: import("svelte").Component<SummaryProps, {}, "">;
type Summary = ReturnType<typeof Summary>;
export default Summary;

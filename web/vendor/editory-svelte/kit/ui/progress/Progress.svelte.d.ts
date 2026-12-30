import type { Snippet } from "svelte";
export type ProgressProps = {
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Progress: import("svelte").Component<ProgressProps, {}, "">;
type Progress = ReturnType<typeof Progress>;
export default Progress;

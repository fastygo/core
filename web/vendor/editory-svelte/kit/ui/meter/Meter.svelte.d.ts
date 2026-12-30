import type { Snippet } from "svelte";
export type MeterProps = {
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Meter: import("svelte").Component<MeterProps, {}, "">;
type Meter = ReturnType<typeof Meter>;
export default Meter;

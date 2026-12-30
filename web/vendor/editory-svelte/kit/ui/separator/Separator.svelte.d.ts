export type SeparatorProps = {
    orientation?: "horizontal" | "vertical";
    decorative?: boolean;
    class?: string;
    [key: string]: unknown;
};
declare const Separator: import("svelte").Component<SeparatorProps, {}, "">;
type Separator = ReturnType<typeof Separator>;
export default Separator;

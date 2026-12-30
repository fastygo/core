import type { Snippet } from "svelte";
export type PictureProps = {
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Picture: import("svelte").Component<PictureProps, {}, "">;
type Picture = ReturnType<typeof Picture>;
export default Picture;

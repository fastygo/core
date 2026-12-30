import type { Snippet } from "svelte";
import type { IconSize } from "./icon.shared";
export type IconProps = {
    size?: IconSize;
    label?: string;
    class?: string;
    children?: Snippet;
    [key: string]: unknown;
};
declare const Icon: import("svelte").Component<IconProps, {}, "">;
type Icon = ReturnType<typeof Icon>;
export default Icon;

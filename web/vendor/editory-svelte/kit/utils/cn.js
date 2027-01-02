import { clsx } from "clsx";
import { twMerge } from "tailwind-merge";
/**
 * Merge class values with Tailwind conflict resolution.
 * Combines clsx + tailwind-merge.
 * Caller-supplied classes win over recipe classes.
 */
export function cn(...inputs) {
    return twMerge(clsx(inputs));
}

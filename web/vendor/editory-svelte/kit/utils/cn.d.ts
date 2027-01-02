import { type ClassValue } from "clsx";
/**
 * Merge class values with Tailwind conflict resolution.
 * Combines clsx + tailwind-merge.
 * Caller-supplied classes win over recipe classes.
 */
export declare function cn(...inputs: ClassValue[]): string;

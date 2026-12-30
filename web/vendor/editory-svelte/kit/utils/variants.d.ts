import type { RecipeKey, VariantRecipe } from "./recipe-types";
export type { RecipeKey, VariantRecipe };
export type Variants = {
    id?: string;
    base: string;
    keys: string[];
    defaults: Record<string, string>;
    byKey: Record<string, Record<string, string>>;
};
export declare function recipeToVariants<R extends VariantRecipe>(recipe: R): Variants;
/**
 * Merge base, variant selections, and optional tail classes.
 * Mirrors the canonical `composeRecipe`.
 */
export declare function compose(v: Variants, selection: Record<string, string>, ...extra: (string | undefined | null | false)[]): string;
/** Selection type for `composeRecipe`. */
export type RecipeSelection<R extends VariantRecipe> = {
    [K in keyof R["byKey"] & string]?: RecipeKey<R, K> | undefined;
};
/** Compose classes from a typed recipe. */
export declare function composeRecipe<R extends VariantRecipe>(recipe: R, selection: RecipeSelection<R>, ...extra: (string | undefined | null | false)[]): string;

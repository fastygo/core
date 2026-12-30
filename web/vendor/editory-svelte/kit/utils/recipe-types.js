/**
 * Type helpers to derive literal unions from `*.variants.json` recipes.
 * Usage:
 *   import buttonRecipe from "./button.variants.json";
 *   type ButtonVariant = RecipeKey<typeof buttonRecipe, "variant">;
 *   // ^? "default" | "destructive" | "ghost" | ...
 */
export {};

import { cn } from "./cn";
import { isDevEnv } from "./env";
export function recipeToVariants(recipe) {
    return {
        id: recipe.id,
        base: recipe.base,
        keys: recipe.keys,
        defaults: recipe.defaults ?? {},
        byKey: recipe.byKey,
    };
}
/**
 * Merge base, variant selections, and optional tail classes.
 * Mirrors the canonical `composeRecipe`.
 */
export function compose(v, selection, ...extra) {
    const parts = [];
    if (v.base.trim() !== "") {
        parts.push(v.base.trim());
    }
    for (const key of v.keys) {
        const choices = v.byKey[key];
        if (!choices)
            continue;
        const selected = (selection[key] ?? "").trim();
        const fallback = (v.defaults[key] ?? "").trim();
        const choice = selected || fallback;
        if (!choice) {
            if (isDevEnv() && Object.keys(choices).length > 0) {
                throw new Error(`[compose] missing default for key "${key}" (recipe id: ${String(v.id ?? "?")})`);
            }
            continue;
        }
        const cls = choices[choice];
        if (cls !== undefined) {
            if (cls.trim() !== "")
                parts.push(cls.trim());
        }
        else if (isDevEnv()) {
            throw new Error(`[compose] unknown variant "${choice}" for key "${key}" (recipe id: ${String(v.id ?? "?")})`);
        }
        // Unknown choices are silently dropped in production to avoid leaking
        // typos into the DOM as literal class names.
    }
    return cn(...parts, ...extra);
}
/** Compose classes from a typed recipe. */
export function composeRecipe(recipe, selection, ...extra) {
    return compose(recipeToVariants(recipe), selection, ...extra);
}

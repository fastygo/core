import { type RecipeKey } from "../../utils";
export declare const iconRecipe: {
    base: string;
    byKey: {
        size: {
            xs: string;
            sm: string;
            md: string;
            lg: string;
            xl: string;
        };
    };
    defaults: {
        size: string;
    };
    id: string;
    keys: string[];
};
export type IconSize = RecipeKey<typeof iconRecipe, "size">;
/** Icon renders span[data-slot=icon]; Label switches to role=img + aria-label. */
export type IconBaseProps = {
    size?: IconSize;
    label?: string;
};
export type IconClassesInput = {
    size?: IconSize;
    className?: string;
};
/** Compose Icon classes without rendering — the cross-runtime `asChild` substitute. */
export declare function iconClasses(input?: IconClassesInput): string;

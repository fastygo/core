// Mirrors src/domain/tags.ts (the SSOT). DO NOT EDIT in generated output.
import { isDevEnv } from "./env";
export const BOX_TAGS = [
    "div", "section", "article", "aside", "header", "footer", "main", "nav", "figure", "search",
    "ul", "ol", "li", "dl", "dt", "dd", "fieldset",
    "table", "thead", "tbody", "tfoot", "tr", "th", "td", "caption", "colgroup", "col",
];
export const TEXT_TAGS = [
    "p", "span", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "figcaption", "pre", "code",
    "small", "strong", "em", "time", "legend", "del", "ins",
];
export const TagGroup = { Box: "Box", Text: "Text" };
const groups = {
    Box: new Set(BOX_TAGS),
    Text: new Set(TEXT_TAGS),
};
const warned = new Set();
export function isAllowedTag(tag, group) {
    return groups[group]?.has(tag.trim().toLowerCase()) ?? false;
}
export function resolveTag(tag, fallback, group) {
    const t = tag?.trim().toLowerCase() ?? "";
    if (!t)
        return fallback;
    if (isAllowedTag(t, group))
        return t;
    if (isDevEnv()) {
        const key = `${group}:${t}`;
        if (!warned.has(key)) {
            warned.add(key);
            console.warn(`[resolveTag] "${t}" is not an allowed ${group} tag; using "${fallback}".`);
        }
    }
    return fallback;
}

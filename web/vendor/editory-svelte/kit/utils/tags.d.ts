export declare const BOX_TAGS: readonly ["div", "section", "article", "aside", "header", "footer", "main", "nav", "figure", "search", "ul", "ol", "li", "dl", "dt", "dd", "fieldset", "table", "thead", "tbody", "tfoot", "tr", "th", "td", "caption", "colgroup", "col"];
export declare const TEXT_TAGS: readonly ["p", "span", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "figcaption", "pre", "code", "small", "strong", "em", "time", "legend", "del", "ins"];
export type BoxTag = (typeof BOX_TAGS)[number];
export type TextTag = (typeof TEXT_TAGS)[number];
export declare const TagGroup: {
    readonly Box: "Box";
    readonly Text: "Text";
};
export type TagGroup = (typeof TagGroup)[keyof typeof TagGroup];
export declare function isAllowedTag(tag: string, group: TagGroup): boolean;
export declare function resolveTag(tag: string | undefined, fallback: string, group: TagGroup): string;

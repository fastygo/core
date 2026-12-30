export type FrontmatterFields = {
    description: string;
    slug: string;
    canonical: string;
    ogTitle: string;
    ogImage: string;
};
export declare const frontmatterKeys: readonly ["description", "slug", "canonical", "ogTitle", "ogImage"];
export declare function emptyFrontmatter(): FrontmatterFields;
export declare function parseFrontmatter(markdown: string): {
    fields: FrontmatterFields;
    body: string;
};
export declare function serializeFrontmatter(fields: FrontmatterFields): string;
export declare function serializeDocument(fields: FrontmatterFields, body: string, original?: string): string;
export declare function bodyOfMarkdown(markdown: string): string;

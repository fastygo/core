export type CodexDocument = {
    id: string;
    version: number;
    name: string;
    body: string;
    locale: string;
};
export type CodexEntryData = {
    id?: string;
    version?: number;
    content?: Record<string, string>;
    slug?: Record<string, string>;
};
type FetchResponse = {
    ok: boolean;
    status: number;
    json: () => Promise<unknown>;
};
export type FetchLike = (input: string, init?: RequestInit) => Promise<FetchResponse>;
export declare function documentFromEntry(data: CodexEntryData, locale?: string): CodexDocument;
export declare function saveEntryRequest(document: CodexDocument, body: string): {
    method: "PATCH";
    headers: {
        "Content-Type": string;
        "If-Match": string;
    };
    body: string;
};
export declare function createCodexHost(options: {
    origin: string;
    collection: string;
    locale?: string;
    fetch?: FetchLike;
    headers?: Record<string, string>;
}): {
    load(id: string): Promise<CodexDocument>;
    save(document: CodexDocument, body: string): Promise<CodexDocument>;
};
export {};

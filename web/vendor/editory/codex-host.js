// Cloud host for one Codex entry. The body is the same Markdown string the
// desktop file host writes. Block ids stay in the editor session.
export function documentFromEntry(data, locale = "en") {
    const body = data.content?.[locale] ?? "";
    const name = data.slug?.[locale] || data.id || "";
    return {
        id: data.id ?? "",
        version: data.version ?? 0,
        name,
        body,
        locale,
    };
}
export function saveEntryRequest(document, body) {
    return {
        method: "PATCH",
        headers: {
            "Content-Type": "application/json",
            "If-Match": `"v${document.version}"`,
        },
        body: JSON.stringify({
            version: document.version,
            content: { [document.locale]: body },
        }),
    };
}
export function createCodexHost(options) {
    const locale = options.locale ?? "en";
    const fetchImpl = options.fetch ?? fetch;
    const origin = options.origin.replace(/\/$/, "");
    const collection = options.collection.replace(/^\//, "");
    async function read(url, init) {
        const response = await fetchImpl(url, init);
        if (!response.ok)
            throw new Error(`codex host failed: ${response.status}`);
        const payload = (await response.json());
        if (!payload.data)
            throw new Error("codex host failed: missing data");
        return documentFromEntry(payload.data, locale);
    }
    return {
        load(id) {
            return read(`${origin}/go-json/go/v2/${collection}/${id}?locale=${encodeURIComponent(locale)}`, {
                headers: options.headers,
            });
        },
        save(document, body) {
            const request = saveEntryRequest(document, body);
            return read(`${origin}/go-json/go/v2/${collection}/${document.id}`, {
                method: request.method,
                headers: { ...options.headers, ...request.headers },
                body: request.body,
            });
        },
    };
}

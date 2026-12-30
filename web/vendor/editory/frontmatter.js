export const frontmatterKeys = [
    "description",
    "slug",
    "canonical",
    "ogTitle",
    "ogImage",
];
export function emptyFrontmatter() {
    return {
        description: "",
        slug: "",
        canonical: "",
        ogTitle: "",
        ogImage: "",
    };
}
export function parseFrontmatter(markdown) {
    const fields = emptyFrontmatter();
    const match = markdown.match(/^---\r?\n([\s\S]*?)\r?\n---(?:\r?\n|$)/);
    if (!match) {
        return { fields, body: markdown };
    }
    for (const line of match[1].split(/\r?\n/)) {
        const split = line.indexOf(":");
        if (split <= 0)
            continue;
        const key = line.slice(0, split).trim();
        if (!isFrontmatterKey(key))
            continue;
        fields[key] = unquoteYaml(line.slice(split + 1).trim());
    }
    return {
        fields,
        body: markdown.slice(match[0].length).replace(/^\r?\n/, ""),
    };
}
export function serializeFrontmatter(fields) {
    const lines = frontmatterKeys
        .filter((key) => fields[key].trim())
        .map((key) => `${key}: ${quoteYaml(fields[key].trim())}`);
    if (!lines.length)
        return "";
    return `---\n${lines.join("\n")}\n---\n\n`;
}
export function serializeDocument(fields, body, original) {
    if (original !== undefined) {
        const match = original.match(/^---\r?\n([\s\S]*?)\r?\n---(?:\r?\n|$)/);
        if (match) {
            const previous = parseFrontmatter(original).fields;
            let lines = match[1].split(/\r?\n/);
            for (const key of frontmatterKeys) {
                if (fields[key] === previous[key])
                    continue;
                const index = lines.findIndex((line) => line.startsWith(key + ":"));
                const value = fields[key].trim()
                    ? key + ": " + JSON.stringify(fields[key].trim())
                    : "";
                if (index < 0) {
                    if (value)
                        lines.push(value);
                    continue;
                }
                let end = index + 1;
                while (end < lines.length && /^(?:\s+|$)/.test(lines[end]))
                    end++;
                lines.splice(index, end - index, ...(value ? [value] : []));
            }
            return "---\n" + lines.join("\n") + "\n---\n\n" + body;
        }
    }
    return serializeFrontmatter(fields) + body.replace(/^\uFEFF/, "");
}
export function bodyOfMarkdown(markdown) {
    return parseFrontmatter(markdown).body;
}
function isFrontmatterKey(key) {
    return frontmatterKeys.includes(key);
}
function unquoteYaml(value) {
    if (value.startsWith('"')) {
        try {
            const parsed = JSON.parse(value);
            if (typeof parsed === "string")
                return parsed;
        }
        catch {
            /* Keep non-JSON YAML scalar handling below. */
        }
    }
    if ((value.startsWith('"') && value.endsWith('"')) ||
        (value.startsWith("'") && value.endsWith("'"))) {
        return unescapeYaml(value.slice(1, -1));
    }
    return value;
}
function unescapeYaml(value) {
    return value.replace(/\\n/g, "\n").replace(/\\"/g, '"').replace(/\\'/g, "'");
}
function quoteYaml(value) {
    if (/[:#\n"']/.test(value) || value !== value.trim()) {
        return `"${value.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\n/g, "\\n")}"`;
    }
    return value;
}

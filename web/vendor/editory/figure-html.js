export function emptyFigure() {
    return {
        src: "",
        alt: "",
        title: "",
        caption: "",
        credit: "",
        layout: "box",
    };
}
export function normalizeFigure(attrs) {
    const layout = attrs.layout;
    return {
        src: stringAttr(attrs.src),
        alt: stringAttr(attrs.alt),
        title: stringAttr(attrs.title),
        caption: stringAttr(attrs.caption),
        credit: stringAttr(attrs.credit),
        layout: layout === "container" || layout === "full" ? layout : "box",
    };
}
export function renderFigureHtml(attrs) {
    const figure = normalizeFigure(attrs);
    const img = `<img src="${escapeAttr(figure.src)}" alt="${escapeAttr(figure.alt)}"${figure.title ? ` title="${escapeAttr(figure.title)}"` : ""}>`;
    let caption = "";
    if (figure.caption || figure.credit) {
        caption = `<figcaption>${escapeText(figure.caption)}${figure.credit ? `<cite>${escapeText(figure.credit)}</cite>` : ""}</figcaption>`;
    }
    return `<figure data-layout="${figure.layout}"${figure.caption ? ` data-caption="${escapeAttr(figure.caption)}"` : ""}${figure.credit ? ` data-credit="${escapeAttr(figure.credit)}"` : ""}>${img}${caption}</figure>`;
}
export function parseFigureHtml(html) {
    const figure = html.match(/<figure\b([^>]*)>([\s\S]*?)<\/figure>/i);
    if (!figure) {
        const imgOnly = html.match(/<img\b([^>]*)\/?>/i);
        if (!imgOnly)
            return null;
        const attrs = parseTagAttrs(imgOnly[1]);
        return normalizeFigure({
            src: attrs.src,
            alt: attrs.alt,
            title: attrs.title,
        });
    }
    const wrap = parseTagAttrs(figure[1]);
    const img = figure[2].match(/<img\b([^>]*)\/?>/i);
    const imgAttrs = img ? parseTagAttrs(img[1]) : {};
    const captionTag = figure[2].match(/<figcaption\b[^>]*>([\s\S]*?)<\/figcaption>/i);
    const creditTag = captionTag?.[1].match(/<cite\b[^>]*>([\s\S]*?)<\/cite>/i);
    const captionText = captionTag
        ? decodeEntities(captionTag[1].replace(/<cite\b[^>]*>[\s\S]*?<\/cite>/i, "")).trim()
        : "";
    return normalizeFigure({
        src: imgAttrs.src,
        alt: imgAttrs.alt,
        title: imgAttrs.title,
        layout: wrap["data-layout"],
        caption: wrap["data-caption"] || captionText,
        credit: wrap["data-credit"] ||
            (creditTag ? decodeEntities(creditTag[1]).trim() : ""),
    });
}
export function parseMarkdownImage(source) {
    const match = source.match(/^!\[([^\]]*)\]\(([^)\s]+)(?:\s+"([^"]*)")?\)/);
    if (!match)
        return null;
    return {
        raw: match[0],
        attrs: normalizeFigure({
            alt: match[1],
            src: match[2],
            title: match[3],
        }),
    };
}
function stringAttr(value) {
    return typeof value === "string" ? value : "";
}
function parseTagAttrs(raw) {
    const attrs = {};
    const pattern = /([:A-Za-z_][:A-Za-z0-9_-]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>`]+)))?/g;
    let match;
    while ((match = pattern.exec(raw))) {
        attrs[match[1]] = decodeEntities(match[2] ?? match[3] ?? match[4] ?? "");
    }
    return attrs;
}
function escapeAttr(value) {
    return value
        .replace(/&/g, "&amp;")
        .replace(/"/g, "&quot;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;");
}
function escapeText(value) {
    return value
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;");
}
function decodeEntities(value) {
    return value
        .replace(/&quot;/g, '"')
        .replace(/&lt;/g, "<")
        .replace(/&gt;/g, ">")
        .replace(/&amp;/g, "&");
}

import { Schema } from "prosemirror-model";
import { schema as markdownSchema } from "prosemirror-markdown";
import { normalizeFigure, emptyFigure } from "./figure-html.js";
import { safeImageURL, safeLinkURL } from "./document-support.js";
let nodes = markdownSchema.spec.nodes;
nodes.forEach((name, spec) => {
    if (name === "doc" || name === "text" || spec.inline)
        return;
    const original = spec.toDOM;
    nodes = nodes.update(name, {
        ...spec,
        attrs: { ...spec.attrs, id: { default: null } },
        toDOM: original
            ? (node) => {
                const dom = original(node);
                if (Array.isArray(dom)) {
                    const [tag, attrs, ...children] = dom;
                    return typeof attrs === "object" && !Array.isArray(attrs)
                        ? [tag, { ...attrs, "data-block-id": node.attrs.id }, ...children]
                        : [
                            tag,
                            { "data-block-id": node.attrs.id },
                            ...dom.slice(1),
                        ];
                }
                return dom;
            }
            : undefined,
    });
});
nodes = nodes.append({
    figureImage: {
        group: "block",
        atom: true,
        draggable: true,
        selectable: true,
        attrs: {
            id: { default: null },
            ...Object.fromEntries(Object.entries(emptyFigure()).map(([k, v]) => [k, { default: v }])),
        },
        parseDOM: [
            {
                tag: "figure",
                getAttrs(dom) {
                    const el = dom, img = el.querySelector("img");
                    if (!img || !safeImageURL(img.getAttribute("src") || ""))
                        return false;
                    return normalizeFigure({
                        src: img.getAttribute("src"),
                        alt: img.getAttribute("alt"),
                        title: img.getAttribute("title"),
                        caption: el.dataset.caption ||
                            el.querySelector("figcaption")?.firstChild?.textContent,
                        credit: el.dataset.credit || el.querySelector("cite")?.textContent,
                        layout: el.dataset.layout,
                    });
                },
            },
        ],
        toDOM(node) {
            const a = normalizeFigure(node.attrs);
            const caption = [
                "figcaption",
                {},
                a.caption,
                ["cite", {}, a.credit],
            ];
            return [
                "figure",
                {
                    class: "longread-figure",
                    "data-block-id": node.attrs.id,
                    "data-layout": a.layout,
                    "data-caption": a.caption,
                    "data-credit": a.credit,
                },
                [
                    "img",
                    {
                        src: safeImageURL(a.src) ? a.src : "",
                        alt: a.alt,
                        title: a.title,
                        draggable: "false",
                    },
                ],
                ...(a.caption || a.credit ? [caption] : []),
            ];
        },
    },
});
const image = nodes.get("image");
nodes = nodes.update("image", {
    ...image,
    toDOM(node) {
        return [
            "img",
            {
                src: safeImageURL(node.attrs.src) ? node.attrs.src : "",
                alt: node.attrs.alt,
                title: node.attrs.title,
            },
        ];
    },
    parseDOM: [
        {
            tag: "img[src]",
            getAttrs(dom) {
                const el = dom, src = el.getAttribute("src") || "";
                return safeImageURL(src)
                    ? {
                        src,
                        alt: el.getAttribute("alt"),
                        title: el.getAttribute("title"),
                    }
                    : false;
            },
        },
    ],
});
let marks = markdownSchema.spec.marks.append({
    strike: {
        parseDOM: [
            { tag: "s" },
            { tag: "del" },
            { style: "text-decoration=line-through" },
        ],
        toDOM: () => ["s", 0],
    },
});
const link = marks.get("link");
marks = marks.update("link", {
    ...link,
    toDOM(mark) {
        return [
            "a",
            {
                href: safeLinkURL(mark.attrs.href) ? mark.attrs.href : "",
                title: mark.attrs.title,
                rel: "noopener noreferrer",
            },
            0,
        ];
    },
    parseDOM: [
        {
            tag: "a[href]",
            getAttrs(dom) {
                const el = dom, href = el.getAttribute("href") || "";
                return safeLinkURL(href)
                    ? { href, title: el.getAttribute("title") }
                    : false;
            },
        },
    ],
});
export const schema = new Schema({ nodes, marks });
export const nodeName = (name) => ({
    bulletList: "bullet_list",
    orderedList: "ordered_list",
    listItem: "list_item",
    codeBlock: "code_block",
    horizontalRule: "horizontal_rule",
    hardBreak: "hard_break",
})[name] || name;
export const markName = (name) => ({ bold: "strong", italic: "em" })[name] || name;

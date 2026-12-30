import MarkdownIt from "markdown-it";
import { MarkdownParser, MarkdownSerializer, defaultMarkdownParser, defaultMarkdownSerializer, } from "prosemirror-markdown";
import { schema } from "./schema.js";
import { parseFigureHtml, renderFigureHtml, normalizeFigure, } from "./figure-html.js";
import { unsupportedMarkdown, safeImageURL } from "./document-support.js";
const tokenizer = new MarkdownIt("commonmark", { html: true }).enable("strikethrough");
tokenizer.validateLink = (url) => !/^(?:javascript|vbscript|data|file):/i.test(url);
tokenizer.core.ruler.after("inline", "editory_figures", (state) => {
    const tokens = state.tokens;
    for (let i = 0; i < tokens.length; i++) {
        const t = tokens[i];
        if (t.type === "html_block") {
            const figure = parseFigureHtml(t.content);
            if (!figure || !safeImageURL(figure.src))
                throw new Error("Unsupported HTML. Use Markdown mode to preserve the source.");
            t.type = "figure";
            t.meta = figure;
        }
        if (t.type === "paragraph_open" &&
            tokens[i + 1]?.type === "inline" &&
            tokens[i + 2]?.type === "paragraph_close") {
            const children = tokens[i + 1].children;
            if (children?.length === 1 && children[0].type === "image") {
                const img = children[0];
                t.type = "figure";
                t.nesting = 0;
                t.meta = normalizeFigure({
                    src: img.attrGet("src"),
                    alt: img.content,
                    title: img.attrGet("title"),
                });
                tokens.splice(i + 1, 2);
            }
        }
    }
});
export const markdownParser = new MarkdownParser(schema, tokenizer, {
    ...defaultMarkdownParser.tokens,
    s: { mark: "strike" },
    figure: { node: "figureImage", getAttrs: (t) => t.meta },
});
export const markdownSerializer = new MarkdownSerializer({
    ...defaultMarkdownSerializer.nodes,
    figureImage(state, node) {
        state.write(renderFigureHtml(node.attrs));
        state.closeBlock(node);
    },
}, {
    ...defaultMarkdownSerializer.marks,
    strike: {
        open: "~~",
        close: "~~",
        mixable: true,
        expelEnclosingWhitespace: true,
    },
});
export function parseMarkdown(source) {
    if (unsupportedMarkdown(source))
        throw new Error("Unsupported Markdown. Keep the original document in source mode.");
    return markdownParser.parse(source);
}
export function serializeMarkdown(doc) {
    return markdownSerializer.serialize(doc);
}

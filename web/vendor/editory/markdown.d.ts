import { MarkdownParser, MarkdownSerializer } from "prosemirror-markdown";
import type { Node } from "prosemirror-model";
export declare const markdownParser: MarkdownParser;
export declare const markdownSerializer: MarkdownSerializer;
export declare function parseMarkdown(source: string): Node;
export declare function serializeMarkdown(doc: Node): string;

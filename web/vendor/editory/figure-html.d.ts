import type { ImageLayout } from "./labels.js";
export type FigureAttrs = {
    src: string;
    alt: string;
    title: string;
    caption: string;
    credit: string;
    layout: ImageLayout;
};
export declare function emptyFigure(): FigureAttrs;
export declare function normalizeFigure(attrs: Partial<FigureAttrs> | Record<string, unknown>): FigureAttrs;
export declare function renderFigureHtml(attrs: Partial<FigureAttrs>): string;
export declare function parseFigureHtml(html: string): FigureAttrs | null;
export declare function parseMarkdownImage(source: string): {
    attrs: FigureAttrs;
    raw: string;
} | null;

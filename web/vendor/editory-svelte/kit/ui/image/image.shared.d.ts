/** Image renders an img element; alt is always emitted. */
export type ImageBaseProps = {
    alt: string;
};
export type ImageClassesInput = {
    className?: string;
};
/** Compose Image classes without rendering — the cross-runtime `asChild` substitute. */
export declare function imageClasses(input?: ImageClassesInput): string;
/** Picture wraps Source candidates and a fallback Image. */
export type PictureBaseProps = {};
export type PictureClassesInput = {
    className?: string;
};
/** Compose Picture classes without rendering — the cross-runtime `asChild` substitute. */
export declare function pictureClasses(input?: PictureClassesInput): string;
/** Source renders a source candidate inside picture. */
export type SourceBaseProps = {};

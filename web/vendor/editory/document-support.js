// Refuse constructs the visual schema cannot preserve; Markdown stays available.
export function unsupportedMarkdown(markdown) {
    const text = markdown
        .replace(/^\x60{3,}[^\n]*\n[\s\S]*?^\x60{3,}\s*$/gm, "")
        .replace(/^~{3,}[^\n]*\n[\s\S]*?^~{3,}\s*$/gm, "")
        .replace(/<figure\b[\s\S]*?<\/figure>/gi, "")
        .replace(/\x60[^\x60\n]*\x60/g, "");
    return (/^\s*\|?.+\|.+\n\s*\|?\s*:?-{3,}/m.test(text) ||
        /^\[\^[^\]]+\]:/m.test(text) ||
        /<\/?[A-Za-z][^>]*>/.test(text) ||
        /^\s*[-*]\s+\[[ xX]\]/m.test(text));
}
export function safeImageURL(value) {
    const src = value.trim();
    return (!!src &&
        !/[\u0000-\u0020]/.test(src) &&
        (/^https?:\/\//i.test(src) || /^(?:\.{0,2}\/)?[\w-][^:]*$/u.test(src)));
}
export function safeLinkURL(value) {
    return /^(?:https?:\/\/|mailto:|contently:\/\/source\/)\S+$/i.test(value.trim());
}

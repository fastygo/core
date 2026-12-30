/** Meter renders a native meter; children are the fallback text. */
export type MeterBaseProps = {};
export type MeterClassesInput = {
    className?: string;
};
/** Compose Meter classes without rendering — the cross-runtime `asChild` substitute. */
export declare function meterClasses(input?: MeterClassesInput): string;

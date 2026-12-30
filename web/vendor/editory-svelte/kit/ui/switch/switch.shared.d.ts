/** Switch renders button[type=button][role=switch]; children render the thumb. */
export type SwitchBaseProps = {
    checked?: boolean;
    disabled?: boolean;
};
export type SwitchClassesInput = {
    className?: string;
};
/** Compose Switch classes without rendering — the cross-runtime `asChild` substitute. */
export declare function switchClasses(input?: SwitchClassesInput): string;

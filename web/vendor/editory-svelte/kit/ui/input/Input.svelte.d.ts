export type InputProps = {
    type?: "text" | "email" | "password" | "search" | "tel" | "url" | "number" | "range" | "date" | "datetime-local" | "month" | "week" | "time" | "color" | "file" | "hidden";
    required?: boolean;
    disabled?: boolean;
    readOnly?: boolean;
    class?: string;
    [key: string]: unknown;
};
declare const Input: import("svelte").Component<InputProps, {}, "">;
type Input = ReturnType<typeof Input>;
export default Input;

// Shared i18n: English and Russian dictionaries from packages/specs/i18n, plus dictionaries
// registered on the server through Panel.AddLocale. The locale list comes from the server
// (/api/meta locales); the locale choice is kept in localStorage.
import enDict from "../../../packages/specs/i18n/en.json";
import ruDict from "../../../packages/specs/i18n/ru.json";

/** A locale code such as "en", "ru" or a code registered with Panel.AddLocale. */
export type Locale = string;
export type LocaleInfo = { code: string; label: string; dir: "ltr" | "rtl" };

export const localeCodeRe = /^[a-z]{2,3}(?:-[a-z0-9]{2,8})*$/;

// Languages written right to left, used before the server list arrives and for codes without a dir.
const rtlLanguages = new Set(["he", "fa", "ur", "yi", "ps", "dv"]);

const en: Record<string, string> = enDict;
const ru: Record<string, string> = ruDict;
const dicts: Record<string, Record<string, string>> = { en, ru };

/** The locales shipped by default; replaced by the server list once /api/meta is loaded. */
export const defaultLocales: LocaleInfo[] = [
  { code: "en", label: "English", dir: "ltr" },
  { code: "ru", label: "Русский", dir: "ltr" },
];

let locales: LocaleInfo[] = defaultLocales;
const listeners = new Set<() => void>();

export function availableLocales(): LocaleInfo[] {
  return locales;
}

export function onLocalesChanged(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

/** Installs the locale list and dictionaries returned by the server. */
export function setAvailableLocales(list: unknown, messages?: unknown): void {
  if (messages && typeof messages === "object") {
    for (const [code, dict] of Object.entries(messages as Record<string, unknown>)) {
      if (dict && typeof dict === "object") {
        const base = code === "ru" ? ru : en;
        dicts[code] = { ...base, ...(dicts[code] ?? {}), ...(dict as Record<string, string>) };
      }
    }
  }
  if (Array.isArray(list)) {
    const next: LocaleInfo[] = [];
    for (const item of list as Record<string, unknown>[]) {
      const code = typeof item?.code === "string" ? item.code.toLowerCase() : "";
      if (!localeCodeRe.test(code) || next.some((l) => l.code === code)) continue;
      const label = typeof item.label === "string" && item.label ? item.label : code.toUpperCase();
      const dir = item.dir === "rtl" || item.dir === "ltr" ? item.dir : directionOf(code);
      next.push({ code, label, dir });
    }
    if (next.length) locales = next;
  }
  for (const fn of listeners) fn();
}

function directionOf(code: string): "ltr" | "rtl" {
  return rtlLanguages.has(code.toLowerCase().split("-")[0]) ? "rtl" : "ltr";
}

/** Text direction of a locale: the server's dir when known, otherwise inferred from the language. */
export function localeDir(l: string): "ltr" | "rtl" {
  const known = locales.find((x) => x.code === l);
  return known ? known.dir : directionOf(l);
}

export function isRTL(l: string): boolean {
  return localeDir(l) === "rtl";
}

export function isKnownLocale(l: string): boolean {
  return locales.some((x) => x.code === l);
}

export function detectLocale(): Locale {
  try {
    const saved = localStorage.getItem("adminity.locale")?.toLowerCase() ?? "";
    // Registered locales are only known after /api/meta; keep any well-formed saved code until then.
    if (saved && localeCodeRe.test(saved)) return saved;
  } catch {}
  const nav = navigator.language?.toLowerCase() ?? "";
  if (nav.startsWith("ru")) return "ru";
  return "en";
}

export function translate(locale: Locale, k: string): string {
  return dicts[locale]?.[k] ?? en[k] ?? k;
}

// Russian labels for generated schema field labels (schema.Label) and common status values.
const ruFields: Record<string, string> = {
  Name: "Имя", Title: "Название", Email: "Эл. почта", Phone: "Телефон", Company: "Компания", Status: "Статус", Stage: "Этап", Pipeline: "Воронка",
  Amount: "Сумма", Currency: "Валюта", Subject: "Тема", Message: "Сообщение", Body: "Текст", Kind: "Тип", Due: "Срок", "Due at": "Срок", "Contact id": "Контакт", "Contact ID": "ID контакта", "Deal id": "Сделка",
  "Contact name": "Имя контакта", "Last activity at": "Последняя активность", "Source dataset id": "Исходный набор данных", "Promoted deal id": "Созданная сделка",
  "Created at": "Создано", "Updated at": "Изменено", "Deleted at": "Удалено", Owner: "Владелец", Notes: "Заметки", Description: "Описание", Done: "Выполнено", "Occurred at": "Дата события", Deals: "Сделки", Contacts: "Контакты", Activities: "Активности", Tasks: "Задачи",
};
const ruValues: Record<string, string> = {
  new: "Новая", open: "Открыта", default: "По умолчанию", won: "Выиграна", lost: "Проиграна", qualified: "Квалифицирована", proposal: "Предложение",
  done: "Выполнено", pending: "Ожидает", active: "Активна", closed: "Закрыта",
};
export function localizeLabel(locale: Locale, label: string): string {
  if (locale === "ru") return ruFields[label] ?? label;
  return label;
}
export function localizeValue(locale: Locale, value: string): string {
  return locale === "ru" ? ruValues[value.toLowerCase()] ?? value : value;
}

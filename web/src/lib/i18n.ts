// Shared i18n: English and Russian dictionaries from packages/specs/i18n, locale kept in localStorage.
import enDict from "../../../packages/specs/i18n/en.json";
import ruDict from "../../../packages/specs/i18n/ru.json";

export type Locale = "en" | "ru";
export function isRTL(l: string): boolean { return l === "he" || l === "fa" || l === "ur"; }

const en: Record<string, string> = enDict;
const ru: Record<string, string> = ruDict;
const dicts: Record<Locale, Record<string, string>> = { en, ru };

export function detectLocale(): Locale {
  try {
    const saved = localStorage.getItem("adminity.locale");
    if (saved === "ru" || saved === "en") return saved;
  } catch {}
  const nav = navigator.language?.toLowerCase() ?? "";
  if (nav.startsWith("ru")) return "ru";
  return "en";
}

export function translate(locale: Locale, k: string): string {
  return dicts[locale][k] ?? en[k] ?? k;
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

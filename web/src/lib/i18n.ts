// Minimal i18n: English and Russian dictionaries, locale kept in localStorage.
export type Locale = "en" | "ru" | "ar";
export function isRTL(l: string): boolean { return l === "ar" || l === "he" || l === "fa" || l === "ur"; }

const en: Record<string, string> = {
  dashboard: "Dashboard", resources: "Resources", plugins: "Plugins", roles: "Roles", appearance: "Appearance",
  signIn: "Sign in", signOut: "Sign out", username: "Username", password: "Password",
  devHint: "Development mode: sign in with admin / admin@123.", prodHint: "Production sign-in is not available until Authfly is connected. Only the development login exists.",
  search: "Search", searchAll: "Search… (Ctrl+K)", filters: "Filters", clear: "Clear", columns: "Columns", export: "Export CSV",
  new: "New", create: "Create", save: "Save", cancel: "Cancel", edit: "Edit", delete: "Delete", restore: "Restore",
  deleteForever: "Delete forever", trash: "Trash", back: "Back", actions: "Actions", selected: "selected",
  all: "All", empty: "No records", emptyTrash: "The trash is empty", loading: "Loading…",
  page: "Page", of: "of", perPage: "Per page", first: "First", previous: "Previous", next: "Next", total: "Total",
  confirmDelete: "Move the selected records to the trash?", confirmForce: "Delete forever? This cannot be undone.",
  saved: "Saved", deleted: "Moved to trash", restored: "Restored", conflict: "This record was changed by someone else.",
  required: "Required", details: "Details", related: "Related", createdAt: "Created", updatedAt: "Updated", deletedAt: "Deleted",
  theme: "Theme", light: "Light", dark: "Dark", system: "System", skin: "Skin", density: "Density", comfortable: "Comfortable", compact: "Compact", language: "Language",
  menu: "Menu", close: "Close", records: "records", recentActivity: "Recent activity", noActivity: "No activity yet", byDay: "Records created per day",
  yes: "Yes", no: "No", none: "—", apply: "Apply", from: "From", to: "To", retry: "Retry", history: "History", historyEmpty: "No changes yet", historyField: "Field", historyBefore: "Before", historyAfter: "After", historyWho: "Who", historyWhen: "When", historyRedacted: "Redacted PII", historyError: "History could not be loaded.", changed: "changed", historyAction_created: "created", historyAction_updated: "updated", historyAction_deleted: "deleted", historyAction_restored: "restored", historyAction_deleted_forever: "deleted forever", step: "Step", addItem: "Add item", remove: "Remove", write: "Write", preview: "Preview", addImages: "Add images", items: "items", download: "Download", restoreConfirm: "Restore this backup? Records created after the backup will be removed.", apiKeys: "MCP API keys", keyName: "Key name", keyEnding: "Ending", keyPrefix: "Key", scopes: "Scopes", expires: "Expires", expiresInDays: "Days", createKey: "Create key", revoke: "Revoke", revoked: "Revoked", keyCreatedOnce: "Copy this key now. It will not be shown again.", copyKey: "Copy", copiedKey: "Copied", newDashboard: "New dashboard", dashboardTitle: "Title", sharedDashboard: "Share with workspace", widgets: "Widgets", deleteConfirm: "Delete this dashboard?", settings: "Settings", runAction: "Run",
  impersonating: "You are signed in as", leaveImpersonation: "Back to my account", signInAs: "Sign in as",
  users: "Users", role: "Role", addRole: "Add role", noAccess: "You may not view this page.",
  shortcuts: "Keyboard shortcuts", unsaved: "You have unsaved changes. Leave this page?",
  exportExcel: "Export Excel", importCsv: "Import CSV", savedViews: "Saved views", saveView: "Save view", viewName: "View name",
  media: "Media", uploadFile: "Upload file", copyLink: "Copy link", copied: "Copied",
  profile: "Profile", displayName: "Display name", email: "Email", timezone: "Timezone", invalidTimezone: "Enter a valid IANA timezone, for example Europe/Moscow.",
  twoFactorStub: "Two-factor sign-in is stubbed behind the auth port and will be enabled with Authfly OIDC.",
  notifications: "Notifications", unread: "unread", moreThan99Unread: "more than 99 unread", markAllRead: "Mark all read", noNotifications: "No notifications",
  workspace: "Workspace", workspaceSwitchFailed: "Could not switch workspace.",
  moveUp: "Move up", moveDown: "Move down", restoring: "Restoring…",
};

const ru: Record<string, string> = {
  dashboard: "Дашборд", resources: "Ресурсы", plugins: "Плагины", roles: "Роли", appearance: "Внешний вид",
  signIn: "Войти", signOut: "Выйти", username: "Логин", password: "Пароль",
  devHint: "Режим разработки: войдите как admin / admin@123.", prodHint: "Вход в рабочем режиме будет доступен после подключения Authfly. Сейчас есть только вход для разработки.",
  search: "Поиск", searchAll: "Поиск… (Ctrl+K)", filters: "Фильтры", clear: "Сбросить", columns: "Столбцы", export: "Экспорт CSV",
  new: "Создать", create: "Создать", save: "Сохранить", cancel: "Отмена", edit: "Изменить", delete: "Удалить", restore: "Восстановить",
  deleteForever: "Удалить навсегда", trash: "Корзина", back: "Назад", actions: "Действия", selected: "выбрано",
  all: "Все", empty: "Нет записей", emptyTrash: "Корзина пуста", loading: "Загрузка…",
  page: "Страница", of: "из", perPage: "На странице", first: "В начало", previous: "Назад", next: "Далее", total: "Итого",
  confirmDelete: "Переместить выбранные записи в корзину?", confirmForce: "Удалить навсегда? Это нельзя отменить.",
  saved: "Сохранено", deleted: "Перемещено в корзину", restored: "Восстановлено", conflict: "Запись изменена другим пользователем.",
  required: "Обязательное поле", details: "Детали", related: "Связанные", createdAt: "Создано", updatedAt: "Изменено", deletedAt: "Удалено",
  theme: "Тема", light: "Светлая", dark: "Тёмная", system: "Системная", skin: "Скин", density: "Плотность", comfortable: "Обычная", compact: "Компактная", language: "Язык",
  menu: "Меню", close: "Закрыть", records: "записей", recentActivity: "Последние действия", noActivity: "Действий пока нет", byDay: "Записи по дням",
  yes: "Да", no: "Нет", none: "—", apply: "Применить", from: "С", to: "По", retry: "Повторить", history: "История", historyEmpty: "Изменений пока нет", historyField: "Поле", historyBefore: "Было", historyAfter: "Стало", historyWho: "Кто", historyWhen: "Когда", historyRedacted: "Скрытые ПДн", historyError: "Не удалось загрузить историю.", changed: "изменено", historyAction_created: "создано", historyAction_updated: "обновлено", historyAction_deleted: "удалено", historyAction_restored: "восстановлено", historyAction_deleted_forever: "удалено навсегда", step: "Шаг", addItem: "Добавить элемент", remove: "Удалить", write: "Редактор", preview: "Предпросмотр", addImages: "Добавить изображения", items: "эл.", download: "Скачать", restoreConfirm: "Восстановить эту резервную копию? Записи, созданные после неё, будут удалены.", apiKeys: "API-ключи MCP", keyName: "Название ключа", keyEnding: "Окончание", keyPrefix: "Ключ", scopes: "Права", expires: "Истекает", expiresInDays: "Дней", createKey: "Создать ключ", revoke: "Отозвать", revoked: "Отозван", keyCreatedOnce: "Скопируйте ключ сейчас. Он больше не будет показан.", copyKey: "Копировать", copiedKey: "Скопировано", newDashboard: "Новый дашборд", dashboardTitle: "Название", sharedDashboard: "Поделиться с командой", widgets: "Виджеты", deleteConfirm: "Удалить этот дашборд?", settings: "Настройки", runAction: "Выполнить",
  impersonating: "Вы вошли как", leaveImpersonation: "Вернуться в свой аккаунт", signInAs: "Войти как",
  users: "Пользователи", role: "Роль", addRole: "Добавить роль", noAccess: "У вас нет доступа к этой странице.",
  shortcuts: "Горячие клавиши", unsaved: "Есть несохранённые изменения. Покинуть страницу?",
  exportExcel: "Экспорт Excel", importCsv: "Импорт CSV", savedViews: "Сохранённые виды", saveView: "Сохранить вид", viewName: "Название вида",
  media: "Медиа", uploadFile: "Загрузить файл", copyLink: "Копировать ссылку", copied: "Скопировано",
  profile: "Профиль", displayName: "Имя", email: "Эл. почта", timezone: "Часовой пояс", invalidTimezone: "Укажите корректный часовой пояс IANA, например Europe/Moscow.",
  twoFactorStub: "Двухфакторный вход заглушён за портом аутентификации и будет включён с Authfly OIDC.",
  notifications: "Уведомления", unread: "непрочитанных", moreThan99Unread: "более 99 непрочитанных", markAllRead: "Прочитать все", noNotifications: "Нет уведомлений",
  workspace: "Пространство", workspaceSwitchFailed: "Не удалось переключить пространство.",
  moveUp: "Переместить вверх", moveDown: "Переместить вниз", restoring: "Восстановление…",
};



const ar: Partial<typeof en> = {
  dashboard: "لوحة التحكم", resources: "الموارد", plugins: "الإضافات", roles: "الأدوار", appearance: "المظهر",
  signIn: "تسجيل الدخول", signOut: "تسجيل الخروج", username: "اسم المستخدم", password: "كلمة المرور",
  devHint: "وضع التطوير: سجّل الدخول باسم admin / admin@123.", prodHint: "تسجيل الدخول في وضع الإنتاج غير متاح حتى يتم ربط Authfly. يتوفر فقط تسجيل الدخول الخاص بالتطوير.",
  search: "بحث", searchAll: "بحث… (Ctrl+K)", filters: "عوامل التصفية", clear: "مسح", columns: "الأعمدة", export: "تصدير",
  new: "جديد", create: "إنشاء", save: "حفظ", cancel: "إلغاء", edit: "تعديل", delete: "حذف", restore: "استعادة",
  deleteForever: "حذف نهائي", trash: "سلة المهملات", back: "رجوع", actions: "الإجراءات", selected: "محدد",
  all: "الكل", empty: "لا توجد بيانات", emptyTrash: "سلة المهملات فارغة", loading: "جارٍ التحميل…",
  page: "صفحة", of: "من", perPage: "لكل صفحة", first: "الأولى", previous: "السابق", next: "التالي", total: "الإجمالي",
  confirmDelete: "هل تريد نقل السجلات المحددة إلى سلة المهملات؟", confirmForce: "هل تريد الحذف نهائيًا؟ لا يمكن التراجع عن هذا الإجراء.",
  saved: "تم الحفظ", deleted: "تم الحذف", restored: "تمت الاستعادة", conflict: "تم تغيير هذا السجل بواسطة مستخدم آخر.",
  required: "مطلوب", details: "التفاصيل", related: "مرتبط", createdAt: "تاريخ الإنشاء", updatedAt: "تاريخ التحديث", deletedAt: "تاريخ الحذف",
  theme: "السمة", light: "فاتح", dark: "داكن", system: "النظام", skin: "النمط", density: "الكثافة", comfortable: "مريح", compact: "مضغوط", language: "اللغة",
  menu: "القائمة", close: "إغلاق", records: "سجلات", recentActivity: "النشاط الأخير", noActivity: "لا يوجد نشاط بعد", byDay: "السجلات المنشأة يوميًا",
  yes: "نعم", no: "لا", none: "—", apply: "تطبيق", from: "من", to: "إلى", retry: "إعادة المحاولة", history: "السجل", historyEmpty: "لا توجد تغييرات بعد", historyField: "الحقل", historyBefore: "قبل", historyAfter: "بعد", historyWho: "بواسطة", historyWhen: "الوقت", historyRedacted: "بيانات شخصية مخفية", historyError: "تعذر تحميل السجل.", changed: "تم التغيير", historyAction_created: "تم الإنشاء", historyAction_updated: "تم التحديث", historyAction_deleted: "تم الحذف", historyAction_restored: "تمت الاستعادة", historyAction_deleted_forever: "تم الحذف نهائيًا", step: "خطوة", addItem: "إضافة عنصر", remove: "إزالة", write: "كتابة", preview: "معاينة", addImages: "إضافة صور", items: "عناصر", download: "تنزيل", restoreConfirm: "هل تريد استعادة هذه النسخة الاحتياطية؟ ستتم إزالة السجلات التي أُنشئت بعدها.", apiKeys: "مفاتيح MCP API", keyName: "اسم المفتاح", keyEnding: "النهاية", keyPrefix: "المفتاح", scopes: "الصلاحيات", expires: "ينتهي", expiresInDays: "الأيام", createKey: "إنشاء مفتاح", revoke: "إبطال", revoked: "مُبطَل", keyCreatedOnce: "انسخ هذا المفتاح الآن. لن يظهر مرة أخرى.", copyKey: "نسخ", copiedKey: "تم النسخ", newDashboard: "لوحة جديدة", dashboardTitle: "العنوان", sharedDashboard: "مشاركة مع مساحة العمل", widgets: "الأدوات", deleteConfirm: "هل تريد حذف لوحة المعلومات هذه؟", settings: "الإعدادات", runAction: "تنفيذ",
  impersonating: "أنت مسجّل الدخول باسم", leaveImpersonation: "العودة إلى حسابي", signInAs: "تسجيل الدخول باسم",
  users: "المستخدمون", role: "الدور", addRole: "إضافة دور", noAccess: "ليس لديك إذن لعرض هذه الصفحة.",
  shortcuts: "اختصارات لوحة المفاتيح", unsaved: "لديك تغييرات غير محفوظة. هل تريد مغادرة هذه الصفحة؟",
  exportExcel: "تصدير Excel", importCsv: "استيراد CSV", savedViews: "طرق العرض المحفوظة", saveView: "حفظ طريقة العرض", viewName: "اسم طريقة العرض",
  media: "الوسائط", uploadFile: "رفع ملف", copyLink: "نسخ الرابط", copied: "تم النسخ",
  profile: "الملف الشخصي", displayName: "الاسم", email: "البريد الإلكتروني", timezone: "المنطقة الزمنية", invalidTimezone: "أدخل منطقة زمنية صالحة بتنسيق IANA، مثل Europe/Moscow.",
  twoFactorStub: "تسجيل الدخول بخطوتين غير مفعّل بعد وسيتم تمكينه مع Authfly OIDC.",
  notifications: "الإشعارات", unread: "غير مقروءة", moreThan99Unread: "أكثر من 99 غير مقروءة", markAllRead: "تعليم الكل كمقروء", noNotifications: "لا توجد إشعارات",
  workspace: "مساحة العمل", workspaceSwitchFailed: "تعذر تبديل مساحة العمل.",
  moveUp: "نقل لأعلى", moveDown: "نقل لأسفل", restoring: "جارٍ الاستعادة…",
};
const dicts: Record<Locale, Record<string, string>> = { en, ru, ar: { ...en, ...ar } as Record<string, string> };
export function detectLocale(): Locale {
  try {
    const saved = localStorage.getItem("adminity.locale");
    if (saved === "ru" || saved === "en" || saved === "ar") return saved;
  } catch {}
  const nav = navigator.language?.toLowerCase() ?? "";
  if (nav.startsWith("ru")) return "ru";
  if (nav.startsWith("ar")) return "ar";
  return "en";
}

export function translate(locale: Locale, k: string): string {
  return dicts[locale][k] ?? en[k] ?? k;
}

// Russian labels for generated schema field labels (schema.Label) and common status values.
const ruFields: Record<string, string> = {
  Name: "Имя", Title: "Название", Email: "Эл. почта", Phone: "Телефон", Company: "Компания", Status: "Статус", Stage: "Этап", Pipeline: "Воронка",
  Amount: "Сумма", Currency: "Валюта", Subject: "Тема", Message: "Сообщение", Body: "Текст", Kind: "Тип", Due: "Срок", "Due at": "Срок", "Contact id": "Контакт", "Deal id": "Сделка",
  "Contact name": "Имя контакта", "Last activity at": "Последняя активность", "Source dataset id": "Исходный набор данных", "Promoted deal id": "Созданная сделка",
  "Created at": "Создано", "Updated at": "Изменено", "Deleted at": "Удалено", Owner: "Владелец", Notes: "Заметки", Description: "Описание", Done: "Выполнено", "Occurred at": "Дата события",
};
const ruValues: Record<string, string> = {
  new: "Новая", open: "Открыта", default: "По умолчанию", won: "Выиграна", lost: "Проиграна", qualified: "Квалифицирована", proposal: "Предложение",
  done: "Выполнено", pending: "Ожидает", active: "Активна", closed: "Закрыта",
};
// Arabic labels for the same generated schema field labels.
const arFields: Record<string, string> = {
  Name: "الاسم", Title: "العنوان", Email: "البريد الإلكتروني", Phone: "الهاتف", Company: "الشركة", Status: "الحالة", Stage: "المرحلة", Pipeline: "مسار العمل",
  Amount: "المبلغ", Currency: "العملة", Subject: "الموضوع", Message: "الرسالة", Body: "النص", Kind: "النوع", Due: "الاستحقاق", "Due at": "موعد الاستحقاق", "Contact id": "جهة الاتصال", "Deal id": "الصفقة",
  "Contact name": "اسم جهة الاتصال", "Last activity at": "آخر نشاط", "Source dataset id": "مجموعة البيانات المصدر", "Promoted deal id": "الصفقة المُنشأة",
  "Created at": "تاريخ الإنشاء", "Updated at": "تاريخ التحديث", "Deleted at": "تاريخ الحذف", Owner: "المالك", Notes: "ملاحظات", Description: "الوصف", Done: "مكتمل", "Occurred at": "وقت الحدوث",
};
export function localizeLabel(locale: Locale, label: string): string {
  if (locale === "ru") return ruFields[label] ?? label;
  if (locale === "ar") return arFields[label] ?? label;
  return label;
}
export function localizeValue(locale: Locale, value: string): string {
  return locale === "ru" ? ruValues[value.toLowerCase()] ?? value : value;
}

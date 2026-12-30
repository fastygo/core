export function formatMoney(n: number, currency: unknown, locale: string): string {
  if (typeof currency === "string" && /^[A-Z]{3}$/.test(currency)) {
    try { return n.toLocaleString(locale, { style: "currency", currency }); } catch {}
  }
  return n.toLocaleString(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 });
}

/** Format a money total, keeping different currencies separate. */
export function formatMoneyTotal(total: number, groups: Record<string, number> | undefined, fieldType: string, locale: string): string {
  const scale = fieldType === "money" ? 100 : 1;
  if (groups && Object.keys(groups).length) {
    return Object.keys(groups).sort().map((c) => formatMoney(groups[c] / scale, c, locale)).join(" + ");
  }
  return formatMoney(total / scale, "", locale);
}

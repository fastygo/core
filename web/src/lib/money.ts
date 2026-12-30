export function formatMoney(n: number, currency: unknown, locale: string): string {
  if (typeof currency === "string" && /^[A-Z]{3}$/.test(currency)) {
    try {
      const parts = new Intl.NumberFormat(locale, {
        style: "currency",
        currency,
        currencyDisplay: "narrowSymbol",
      }).formatToParts(n);
      return parts
        .map((p) =>
          p.type === "currency" && /[A-Za-z]/.test(p.value) && /[^A-Za-z]/.test(p.value)
            ? `\u2066${p.value}\u2069`
            : p.value,
        )
        .join("");
    } catch {}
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

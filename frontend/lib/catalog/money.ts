const integers = new Intl.NumberFormat("pt-BR", { maximumFractionDigits: 0 });

export function formatOfferingPrice(cents: number): string {
  const amount = BigInt(cents);
  const sign = amount < 0n ? "-" : "";
  const value = amount < 0n ? -amount : amount;
  return `R$\u00a0${sign}${integers.format(value / 100n)},${String(value % 100n).padStart(2, "0")}`;
}

/** Formats cents as the editable text accepted by parseMoneyCents. */
export function formatMoneyInput(cents: number): string {
  const value = BigInt(cents);
  return `${value / 100n},${String(value % 100n).padStart(2, "0")}`;
}

/** Reads a non-negative amount without rounding. Thousand separators are refused. */
export function parseMoneyCents(text: string): bigint | undefined {
  const match = /^(\d+)(?:[,.](\d{1,2}))?$/.exec(text.trim());
  return match
    ? BigInt(match[1]) * 100n + BigInt((match[2] ?? "").padEnd(2, "0"))
    : undefined;
}

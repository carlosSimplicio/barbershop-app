export function intervalLabel(months: number): string {
  if (months === 1) return "Mensal";
  if (months === 12) return "Anual";
  return `${months} meses`;
}

export function intervalDescription(months: number): string {
  if (months === 1) return "por mês";
  if (months === 12) return "por ano";
  return `a cada ${months} meses`;
}

export function subscriptionDateTime(timeZone: string) {
  return new Intl.DateTimeFormat("pt-BR", {
    dateStyle: "short",
    timeStyle: "short",
    timeZone,
  });
}

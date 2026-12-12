import {
  bookingLocalDate,
  isBookingDate,
} from "@/lib/establishment/public-booking";

export type FinancialPeriod = { start: string; end: string };
export type FinancialPeriodErrors = Partial<
  Record<keyof FinancialPeriod, string>
>;

/** Mirrors the backend limit: one year, leap years included. */
export const MAX_PERIOD_DAYS = 366;
const millisecondsPerDay = 86_400_000;

// Civil dates carry no instant, so they are formatted in the zone they are parsed in.
const civilDates = new Intl.DateTimeFormat("pt-BR", { timeZone: "UTC" });

export const periodMessages = {
  startRequired: "Informe a data inicial do período.",
  endRequired: "Informe a data final do período.",
  order: "Informe uma data final igual ou posterior à inicial.",
  tooLong: `Informe um período de até ${MAX_PERIOD_DAYS} dias.`,
};

/** Convenience validation only; the backend keeps the authoritative rules. */
export function validatePeriod(period: FinancialPeriod): FinancialPeriodErrors {
  const errors: FinancialPeriodErrors = {};
  if (!isBookingDate(period.start)) errors.start = periodMessages.startRequired;
  if (!isBookingDate(period.end)) errors.end = periodMessages.endRequired;
  if (errors.start || errors.end) return errors;
  const days = periodDays(period);
  if (days < 1) errors.end = periodMessages.order;
  else if (days > MAX_PERIOD_DAYS) errors.end = periodMessages.tooLong;
  return errors;
}

/** Checks the effective period of a response, which must repeat the requested one. */
export function isEffectivePeriod(
  start: unknown,
  end: unknown,
  requested: FinancialPeriod | undefined,
): boolean {
  return (
    typeof start === "string" &&
    typeof end === "string" &&
    Object.keys(validatePeriod({ start, end })).length === 0 &&
    (requested === undefined ||
      (start === requested.start && end === requested.end))
  );
}

export function civilDateLabel(date: string) {
  return civilDates.format(new Date(`${date}T00:00:00Z`));
}

/**
 * Moves a date of the server by the days that passed in the zone since it was read.
 * Only the advance of the browser clock counts, so a browser on the wrong day still starts from
 * the date of the server. A clock off by hours can only move the turn of the day.
 */
export function advanceCivilDate(
  date: string,
  timeZone: string,
  readAt: number,
) {
  const dayAt = (instant: number) =>
    Date.parse(`${bookingLocalDate(new Date(instant), timeZone)}T00:00:00Z`);
  const advance = Math.max(0, dayAt(Date.now()) - dayAt(readAt));
  return new Date(Date.parse(`${date}T00:00:00Z`) + advance)
    .toISOString()
    .slice(0, 10);
}

function periodDays({ start, end }: FinancialPeriod) {
  return (
    (Date.parse(`${end}T00:00:00Z`) - Date.parse(`${start}T00:00:00Z`)) /
      millisecondsPerDay +
    1
  );
}

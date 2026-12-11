// Mirrors the API: a professional registers walk-ins of today and of this many previous civil days.
export const PROFESSIONAL_WALK_IN_PAST_DAYS = 1;

const dayLabels = ["Hoje", "Ontem"];

export type WalkInDay = { date: string; label: string };

/** Lists the civil dates, from today back, in which a professional may register. */
export function professionalWalkInDays(today: string): WalkInDay[] {
  // Civil dates are counted on the UTC calendar, so no zone offset changes their length.
  const midnight = Date.parse(`${today}T00:00:00Z`);
  return Array.from(
    { length: PROFESSIONAL_WALK_IN_PAST_DAYS + 1 },
    (_, daysBack) => {
      const date = new Date(midnight);
      date.setUTCDate(date.getUTCDate() - daysBack);
      const value = date.toISOString().slice(0, 10);
      const [, month, day] = value.split("-");
      return { date: value, label: `${dayLabels[daysBack]}, ${day}/${month}` };
    },
  );
}

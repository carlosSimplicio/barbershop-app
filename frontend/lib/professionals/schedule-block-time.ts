type LocalMinute = { value: string; offset: string };

const millisecondsPerDay = 24 * 60 * 60 * 1000;

export function scheduleBlockTimeFormatter(timeZone: string) {
  return new Intl.DateTimeFormat("en-CA-u-ca-iso8601-nu-latn", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZoneName: "longOffset",
  });
}

function localMinuteAt(
  instant: number,
  formatter: Intl.DateTimeFormat,
): LocalMinute {
  const parts = Object.fromEntries(
    formatter.formatToParts(instant).map(({ type, value }) => [type, value]),
  );
  return {
    value: `${parts.year.padStart(4, "0")}-${parts.month}-${parts.day}T${parts.hour}:${parts.minute}`,
    offset: parts.timeZoneName.slice(3) || "Z",
  };
}

export function scheduleBlockTimeDraft(
  timestamp: string,
  formatter: Intl.DateTimeFormat,
) {
  const time = localMinuteAt(Date.parse(timestamp), formatter);
  return { value: time.value, preferred: `${time.value}:00${time.offset}` };
}

export function scheduleBlockTimeOptions(
  value: string,
  formatter: Intl.DateTimeFormat,
) {
  const reference = Date.parse(`${value}:00Z`);
  if (
    !Number.isFinite(reference) ||
    new Date(reference).toISOString().slice(0, 16) !== value
  )
    return [];

  // Sample both sides of a possible offset transition, then verify the local time
  // after converting each candidate back to the establishment's zone.
  const offsets = new Set(
    [-millisecondsPerDay, 0, millisecondsPerDay].map(
      (delta) => localMinuteAt(reference + delta, formatter).offset,
    ),
  );
  return [...offsets]
    .map((offset) => `${value}:00${offset}`)
    .filter((candidate) => {
      const instant = Date.parse(candidate);
      return (
        Number.isFinite(instant) &&
        /^\d{4}-/.test(new Date(instant).toISOString()) &&
        localMinuteAt(instant, formatter).value === value
      );
    })
    .sort((left, right) => Date.parse(left) - Date.parse(right));
}

"use client";

import { useEffect, useState } from "react";

import {
  getPublicBookingAvailability,
  type AvailabilitySelection,
  type PublicAvailability,
} from "@/lib/establishment/public-booking-api";

type AvailabilityView = PublicAvailability | { state: "idle" | "loading" };

type CompletedRequest = { key: string; availability: PublicAvailability };

export function useBookingAvailability(
  slug: string,
  { serviceId, professionalId, date, timeZone }: AvailabilitySelection,
  revision: number,
): AvailabilityView {
  const [completed, setCompleted] = useState<CompletedRequest>();
  const enabled = Boolean(serviceId && professionalId && date);
  const key = JSON.stringify([
    slug,
    serviceId,
    professionalId,
    date,
    timeZone,
    revision,
  ]);

  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    const finish = (availability: PublicAvailability) => {
      if (!controller.signal.aborted) setCompleted({ key, availability });
    };
    void getPublicBookingAvailability(
      slug,
      { serviceId, professionalId, date, timeZone },
      controller.signal,
    ).then(finish, () => finish({ state: "error" }));
    return () => controller.abort();
  }, [date, enabled, key, professionalId, serviceId, slug, timeZone]);

  if (!enabled) return { state: "idle" };
  return completed?.key === key ? completed.availability : { state: "loading" };
}

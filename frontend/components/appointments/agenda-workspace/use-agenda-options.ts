import { useEffect, useEffectEvent, useState } from "react";

import { listAgendaOptions } from "@/lib/appointments/agenda-api";
import { isAgendaTimeZone } from "@/lib/appointments/agenda-display";
import {
  isBookingOptions,
  type BookingOptions,
} from "@/lib/establishment/public-booking";

/** Reads the active services and professionals; null reports a failed read. */
export function useAgendaOptions(
  onSessionRefused: (requiresPasswordChange: boolean) => void,
) {
  const [options, setOptions] = useState<BookingOptions | null>();
  const [revision, setRevision] = useState(0);
  const sessionRefused = useEffectEvent(onSessionRefused);

  useEffect(() => {
    const controller = new AbortController();
    void listAgendaOptions(controller.signal)
      .then((response) => {
        if (controller.signal.aborted) return;
        if (
          response.status === 401 ||
          (response.state === "error" &&
            response.error.code === "password_change_required")
        ) {
          sessionRefused(response.status !== 401);
          return;
        }
        setOptions(
          response.state === "success" &&
            response.status === 200 &&
            isBookingOptions(response.data) &&
            isAgendaTimeZone(response.data.time_zone)
            ? response.data
            : null,
        );
      })
      .catch(() => {
        if (!controller.signal.aborted) setOptions(null);
      });
    return () => controller.abort();
  }, [revision]);

  function reloadOptions() {
    setOptions(undefined);
    setRevision((value) => value + 1);
  }

  return { options, setOptions, reloadOptions };
}

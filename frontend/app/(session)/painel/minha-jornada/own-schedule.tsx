"use client";

import { useCallback, useState } from "react";
import { ScheduleBlocks } from "@/components/professionals/schedule-blocks/schedule-blocks";
import { WeeklyScheduleEditor } from "@/components/professionals/weekly-schedule-editor/weekly-schedule-editor";
import { useAuthSession } from "@/components/session/auth-provider/auth-provider";

type ActiveOperation = "weekly" | "blocks" | null;

export function OwnSchedule() {
  const { state } = useAuthSession();
  if (state.status !== "authenticated") return null;

  return (
    <OwnScheduleContent
      key={JSON.stringify([
        state.principal.establishment_id,
        state.principal.user_id,
      ])}
      professionalId={state.principal.user_id}
    />
  );
}

function OwnScheduleContent({ professionalId }: { professionalId: string }) {
  const [unauthorized, setUnauthorized] = useState(false);
  const [readOnly, setReadOnly] = useState(false);
  const [active, setActive] = useState<ActiveOperation>(null);
  const invalidate = () => setUnauthorized(true);
  const refuseWrite = () => setReadOnly(true);
  const trackWeekly = useCallback((pending: boolean) => {
    setActive((current) =>
      pending ? "weekly" : current === "weekly" ? null : current,
    );
  }, []);
  const trackBlocks = useCallback((pending: boolean) => {
    setActive((current) =>
      pending ? "blocks" : current === "blocks" ? null : current,
    );
  }, []);

  if (unauthorized) return null;
  return (
    <>
      <ScheduleBlocks
        professionalId={professionalId}
        canWrite={!readOnly}
        busy={active === "weekly"}
        onBusyChange={trackBlocks}
        onReadOnly={refuseWrite}
        onUnauthorized={invalidate}
      />
      <WeeklyScheduleEditor
        professionalId={professionalId}
        canWrite={!readOnly}
        blocked={active === "blocks"}
        onBusyChange={trackWeekly}
        onReadOnly={refuseWrite}
        onUnauthorized={invalidate}
      />
    </>
  );
}

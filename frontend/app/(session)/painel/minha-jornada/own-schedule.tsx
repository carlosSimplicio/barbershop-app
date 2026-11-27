"use client";

import { useState } from "react";
import { ScheduleBlocks } from "@/components/professionals/schedule-blocks/schedule-blocks";
import { WeeklyScheduleEditor } from "@/components/professionals/weekly-schedule-editor/weekly-schedule-editor";
import { useAuthSession } from "@/components/session/auth-provider/auth-provider";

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
  const invalidate = () => setUnauthorized(true);

  if (unauthorized) return null;
  return (
    <>
      <ScheduleBlocks
        professionalId={professionalId}
        onUnauthorized={invalidate}
      />
      <WeeklyScheduleEditor
        professionalId={professionalId}
        onUnauthorized={invalidate}
      />
    </>
  );
}

import type {
  AgendaAppointment,
  AgendaWalkIn,
} from "@/lib/appointments/agenda-api";
import type { agendaTimeFormatters } from "@/lib/appointments/agenda-display";
import type { AgendaRecord } from "@/lib/appointments/agenda-records";

import type { AgendaStateAction } from "./agenda-state-modal";
import type { AgendaClockSample } from "./agenda-walk-in-modal";
import type { AgendaWalkInAction } from "./agenda-walk-in-change-modal";

export type AgendaEditor =
  | {
      kind: "booking";
      date: string;
      timeZone: string;
      origin?: AgendaAppointment;
    }
  | {
      kind: "state";
      action: AgendaStateAction;
      timeZone: string;
      origin: AgendaAppointment;
    }
  | { kind: "history"; record: AgendaRecord }
  | {
      kind: "walk-in";
      openedAt: number;
      clock: AgendaClockSample;
      listedDate: string;
      timeZone: string;
    }
  | {
      kind: "walk-in-change";
      action: AgendaWalkInAction;
      timeZone: string;
      origin: AgendaWalkIn;
    }
  | { kind: "alerts" };

export type AgendaRowProps = {
  owner: boolean;
  canWrite: boolean;
  /** Keeps every row still while a modal is open. */
  disabled: boolean;
  date: string;
  timeZone: string;
  formatters: ReturnType<typeof agendaTimeFormatters>;
  onEdit: (trigger: HTMLButtonElement, editor: AgendaEditor) => void;
};

import type { AgendaAppointment } from "@/lib/appointments/agenda-api";
import type { agendaTimeFormatters } from "@/lib/appointments/agenda-display";

import type { AgendaStateAction } from "./agenda-state-modal";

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
  | { kind: "history"; origin: AgendaAppointment }
  | { kind: "walk-in"; openedAt: number; listedDate: string; timeZone: string }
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

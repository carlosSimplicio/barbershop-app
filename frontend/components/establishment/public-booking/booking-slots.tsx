import { Button } from "@/components/ui";
import {
  bookingTimeFormatter,
  type BookingSlot,
} from "@/lib/establishment/public-booking";

import styles from "./public-booking.module.css";

type Props = {
  slots: BookingSlot[];
  timeZone: string;
  selected: string;
  disabled: boolean;
  onSelect: (startsAt: string) => void;
};

export function BookingSlots({
  slots,
  timeZone,
  selected,
  disabled,
  onSelect,
}: Props) {
  const format = bookingTimeFormatter(timeZone);
  return (
    <fieldset className={styles.hours}>
      <legend>Horários disponíveis</legend>
      <div className={styles.slots}>
        {slots.map(({ starts_at: startsAt }) => (
          <Button
            key={startsAt}
            variant={selected === startsAt ? "primary" : "secondary"}
            aria-pressed={selected === startsAt}
            disabled={disabled}
            onClick={() => onSelect(startsAt)}
          >
            {format.format(new Date(startsAt))}
          </Button>
        ))}
      </div>
    </fieldset>
  );
}

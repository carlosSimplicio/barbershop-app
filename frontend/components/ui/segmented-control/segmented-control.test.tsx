import { fireEvent, render, screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";

import { SegmentedControl } from "./segmented-control";

test("identifica a opção atual e informa somente uma troca", () => {
  const onChange = vi.fn();
  render(
    <SegmentedControl
      label="Visão"
      options={[
        { value: "day", label: "Dia" },
        { value: "week", label: "Semana" },
      ]}
      value="day"
      onChange={onChange}
    />,
  );
  expect(screen.getByRole("group", { name: "Visão" })).toBeVisible();
  const day = screen.getByRole("button", { name: "Dia" });
  const week = screen.getByRole("button", { name: "Semana" });
  expect(day).toHaveAttribute("aria-pressed", "true");
  expect(week).toHaveAttribute("aria-pressed", "false");
  fireEvent.click(day);
  expect(onChange).not.toHaveBeenCalled();
  fireEvent.click(week);
  expect(onChange).toHaveBeenCalledExactlyOnceWith("week");
});

import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { expect, test } from "vitest";

import { localTimeFormatter, resolveLocalTime } from "@/lib/time/local-time";

import { LocalTimeField } from "./local-time-field";

const formatter = localTimeFormatter("America/New_York");

function Example({ day, value }: { day?: string; value: string }) {
  const [draft, setDraft] = useState(() => resolveLocalTime(value, formatter));
  return (
    <>
      <LocalTimeField
        label="Horário"
        draft={draft}
        formatter={formatter}
        day={day}
        disabled={false}
        onChange={setDraft}
      />
      <output>{draft.timestamp ?? "inválido"}</output>
    </>
  );
}

test("pede o deslocamento somente quando o relógio repete o minuto", () => {
  render(<Example value="2030-11-03T12:00" />);
  expect(screen.queryByLabelText(/Deslocamento/)).not.toBeInTheDocument();
  fireEvent.change(screen.getByLabelText("Horário"), {
    target: { value: "2030-11-03T01:30" },
  });
  fireEvent.change(screen.getByLabelText("Deslocamento do horário"), {
    target: { value: "2030-11-03T01:30:00-05:00" },
  });
  expect(screen.getByRole("status")).toHaveTextContent(
    "2030-11-03T01:30:00-05:00",
  );
});

test("mantém a data fixa e recusa um horário vazio ou inexistente", () => {
  render(<Example day="2030-03-10" value="2030-03-10T12:00" />);
  const field = screen.getByLabelText("Horário");
  expect(field).toHaveValue("12:00");
  fireEvent.change(field, { target: { value: "13:15" } });
  expect(screen.getByRole("status")).toHaveTextContent(
    "2030-03-10T13:15:00-04:00",
  );
  for (const value of ["02:30", ""]) {
    fireEvent.change(field, { target: { value } });
    expect(screen.getByRole("status")).toHaveTextContent("inválido");
  }
});

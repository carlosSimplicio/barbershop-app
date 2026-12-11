import { render, screen, within } from "@testing-library/react";
import { expect, test } from "vitest";

import { MetricGroup } from "./metric-group";

test("associa cada indicador ao próprio rótulo e informa a atualização", () => {
  const { rerender } = render(
    <MetricGroup
      label="Indicadores de exemplo"
      metrics={[
        { key: "count", label: "Atendimentos", value: "3" },
        { key: "revenue", label: "Faturamento", value: "R$ 90,00" },
      ]}
    />,
  );
  const group = screen.getByLabelText("Indicadores de exemplo");
  expect(group).toHaveAttribute("aria-busy", "false");
  const terms = within(group).getAllByRole("term");
  const values = within(group).getAllByRole("definition");
  expect(terms.map((term) => term.textContent)).toEqual([
    "Atendimentos",
    "Faturamento",
  ]);
  expect(values.map((value) => value.textContent)).toEqual(["3", "R$ 90,00"]);

  rerender(<MetricGroup busy label="Indicadores de exemplo" metrics={[]} />);
  expect(screen.getByLabelText("Indicadores de exemplo")).toHaveAttribute(
    "aria-busy",
    "true",
  );
});

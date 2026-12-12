import { render, screen, within } from "@testing-library/react";
import { expect, test } from "vitest";

import { DataTable } from "./data-table";

test("identifica a tabela, as colunas e a região de rolagem acessível pelo teclado", () => {
  render(
    <DataTable
      caption="Despesas pagas"
      columns={[
        { title: "Descrição", render: (item) => item.description },
        { title: "Valor", numeric: true, render: (item) => item.amount },
      ]}
      rows={[{ id: "fixture", description: "Aluguel", amount: "R$ 10,00" }]}
    />,
  );

  const region = screen.getByRole("region", { name: "Despesas pagas" });
  expect(region).toHaveAttribute("tabindex", "0");
  const table = within(region).getByRole("table", { name: "Despesas pagas" });
  expect(
    within(table).getByRole("columnheader", { name: "Valor" }),
  ).toHaveAttribute("scope", "col");
  expect(within(table).getByRole("cell", { name: "R$ 10,00" })).toBeVisible();
  region.focus();
  expect(region).toHaveFocus();
});

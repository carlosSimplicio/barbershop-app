import { fireEvent, render, screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";

import { MAX_PAGE_OFFSET } from "@/lib/api/pagination";

import { PageNavigation } from "./page-navigation";

test("usa o tamanho da página recebida para calcular avanço, retorno e número da página", () => {
  const onPageChange = vi.fn();
  render(
    <PageNavigation
      label="Paginação de registros"
      page={{ limit: 2, offset: 2, has_more: true }}
      onPageChange={onPageChange}
    />,
  );
  expect(screen.getByText("Página 2")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Anterior" }));
  expect(onPageChange).toHaveBeenLastCalledWith(0);
  fireEvent.click(screen.getByRole("button", { name: "Próxima" }));
  expect(onPageChange).toHaveBeenLastCalledWith(4);
});

test.each([
  {
    offset: 0,
    has_more: true,
    busy: false,
    previousDisabled: true,
    nextDisabled: false,
  },
  {
    offset: 2,
    has_more: false,
    busy: false,
    previousDisabled: false,
    nextDisabled: true,
  },
  {
    offset: 2,
    has_more: true,
    busy: true,
    previousDisabled: true,
    nextDisabled: true,
  },
  {
    offset: MAX_PAGE_OFFSET - 1,
    has_more: true,
    busy: false,
    previousDisabled: false,
    nextDisabled: true,
  },
])(
  "respeita fronteiras de paginação e operações pendentes: %j",
  ({ offset, has_more, busy, previousDisabled, nextDisabled }) => {
    render(
      <PageNavigation
        label="Paginação de registros"
        busy={busy}
        page={{ limit: 2, offset, has_more }}
        onPageChange={vi.fn()}
      />,
    );
    expect(
      screen.getByRole("button", { name: "Anterior" }).hasAttribute("disabled"),
    ).toBe(previousDisabled);
    expect(
      screen.getByRole("button", { name: "Próxima" }).hasAttribute("disabled"),
    ).toBe(nextDisabled);
  },
);

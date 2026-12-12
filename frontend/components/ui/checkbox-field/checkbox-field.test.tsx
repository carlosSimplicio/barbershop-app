import { fireEvent, render, screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";

import { CheckboxField } from "./checkbox-field";

test("alterna pelo rótulo e respeita o estado desabilitado", () => {
  const onChange = vi.fn();
  const { rerender } = render(
    <CheckboxField label="Já foi paga" onChange={onChange} />,
  );
  const control = screen.getByRole("checkbox", { name: "Já foi paga" });
  expect(control).not.toBeChecked();
  fireEvent.click(screen.getByText("Já foi paga"));
  expect(control).toBeChecked();
  expect(onChange).toHaveBeenCalledOnce();
  rerender(<CheckboxField label="Já foi paga" disabled onChange={onChange} />);
  expect(control).toBeDisabled();
});

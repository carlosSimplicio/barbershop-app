"use client";

import { useState } from "react";
import type { FormEvent, ReactNode } from "react";

import { Button, TextField } from "@/components/ui";
import {
  validatePeriod,
  type FinancialPeriod,
  type FinancialPeriodErrors,
} from "@/lib/finance/period";

import styles from "./period-filter.module.css";

export type PeriodDraft = {
  values: FinancialPeriod;
  errors: FinancialPeriodErrors;
  edit: (field: keyof FinancialPeriod, value: string) => void;
  /** Shows the period a response used, unless the fields were already edited. */
  showEffective: (period: FinancialPeriod) => void;
  /** Returns the period to consult, or undefined after showing the errors. */
  validate: () => FinancialPeriod | undefined;
};

export function usePeriodDraft(): PeriodDraft {
  const [values, setValues] = useState<FinancialPeriod>({ start: "", end: "" });
  const [edited, setEdited] = useState(false);
  const [errors, setErrors] = useState<FinancialPeriodErrors>({});
  return {
    values,
    errors,
    edit(field, value) {
      setEdited(true);
      setValues((current) => ({ ...current, [field]: value }));
      setErrors((current) => ({ ...current, [field]: undefined }));
    },
    showEffective(period) {
      if (!edited) setValues(period);
    },
    validate() {
      const next = validatePeriod(values);
      setErrors(next);
      return Object.keys(next).length > 0 ? undefined : { ...values };
    },
  };
}

export function PeriodFilter({
  draft,
  onConsult,
  children,
  label = "Período",
}: {
  draft: PeriodDraft;
  children?: ReactNode;
  label?: string;
  onConsult: (period: FinancialPeriod) => void;
}) {
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const period = draft.validate();
    if (period) onConsult(period);
  }
  return (
    <form
      aria-label={label}
      className={styles.period}
      noValidate
      onSubmit={submit}
    >
      <TextField
        label="Data inicial"
        type="date"
        value={draft.values.start}
        error={draft.errors.start}
        onChange={(event) => draft.edit("start", event.currentTarget.value)}
      />
      <TextField
        label="Data final"
        type="date"
        value={draft.values.end}
        error={draft.errors.end}
        onChange={(event) => draft.edit("end", event.currentTarget.value)}
      />
      {children}
      <Button className={styles.submit} type="submit">
        Consultar
      </Button>
    </form>
  );
}

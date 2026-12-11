import { formatOfferingPrice } from "@/lib/catalog/money";
import type {
  CommissionRule,
  DefaultCommission,
  ServiceCommission,
} from "./commission-api";

type CommissionType = CommissionRule["type"];
export type CommissionDraft = { type: CommissionType; value: string };

const MAX_RATE_BASIS_POINTS = 10_000;
const MAX_AMOUNT_CENTS = Number.MAX_SAFE_INTEGER;

export const commissionFields = {
  percentage: {
    label: "Percentual (%)",
    hint: `De 0% a ${formatDecimal(MAX_RATE_BASIS_POINTS)}%. Use até duas casas decimais.`,
  },
  fixed: {
    label: "Valor fixo (R$)",
    hint: `De ${formatOfferingPrice(0)} a ${formatOfferingPrice(MAX_AMOUNT_CENTS)}. Digite o valor sem separador de milhar, com até duas casas decimais.`,
  },
};

function formatDecimal(units: number) {
  const digits = String(units).padStart(3, "0");
  return `${digits.slice(0, -2)},${digits.slice(-2)}`;
}

export function toCommissionDraft(rule: CommissionRule): CommissionDraft {
  const units =
    rule.type === "percentage" ? rule.rate_basis_points : rule.amount_cents;
  return { type: rule.type, value: formatDecimal(units) };
}

export function parseCommissionDraft(
  draft: CommissionDraft,
): CommissionRule | null {
  const decimal = /^(\d+)(?:[,.](\d{1,2}))?$/.exec(draft.value.trim());
  if (!decimal) return null;

  const units = Number(decimal[1] + (decimal[2] ?? "").padEnd(2, "0"));
  const maximum =
    draft.type === "percentage" ? MAX_RATE_BASIS_POINTS : MAX_AMOUNT_CENTS;
  if (!validUnits(units, maximum)) return null;
  return draft.type === "percentage"
    ? { type: "percentage", rate_basis_points: units }
    : { type: "fixed", amount_cents: units };
}

function validUnits(value: unknown, maximum: number) {
  return (
    typeof value === "number" &&
    Number.isSafeInteger(value) &&
    value >= 0 &&
    value <= maximum
  );
}

function isCommissionRule(value: unknown): value is CommissionRule {
  if (
    !value ||
    typeof value !== "object" ||
    !("type" in value) ||
    Object.keys(value).length !== 2
  )
    return false;

  if (value.type === "percentage") {
    return (
      "rate_basis_points" in value &&
      validUnits(value.rate_basis_points, MAX_RATE_BASIS_POINTS)
    );
  }
  return (
    value.type === "fixed" &&
    "amount_cents" in value &&
    validUnits(value.amount_cents, MAX_AMOUNT_CENTS)
  );
}

export function isDefaultCommission(
  value: unknown,
): value is DefaultCommission {
  if (!value || typeof value !== "object") return false;
  const record = value as Partial<DefaultCommission>;
  return (
    typeof record.can_write === "boolean" && isCommissionRule(record.commission)
  );
}

export function isServiceCommission(
  value: unknown,
): value is ServiceCommission {
  if (!value || typeof value !== "object") return false;
  const record = value as Partial<ServiceCommission>;
  return (
    typeof record.can_write === "boolean" &&
    (record.commission === null || isCommissionRule(record.commission)) &&
    isCommissionRule(record.default_commission)
  );
}

export function formatCommissionRule(rule: CommissionRule) {
  return rule.type === "percentage"
    ? `${formatDecimal(rule.rate_basis_points)}%`
    : formatOfferingPrice(rule.amount_cents);
}

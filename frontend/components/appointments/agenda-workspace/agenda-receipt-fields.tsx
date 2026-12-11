import { AffixedInput, Field, SelectField } from "@/components/ui";
import { useFieldControl } from "@/components/ui/field/field";
import {
  agendaPaymentMethods,
  isAgendaPaymentMethod,
} from "@/lib/appointments/agenda-display";
import {
  chargedAmountMessage,
  parseChargedAmount,
  type AgendaReceiptDraft,
} from "@/lib/appointments/agenda-receipt";
import { formatOfferingPrice } from "@/lib/catalog/money";

type AgendaReceiptFieldsProps = {
  draft: AgendaReceiptDraft;
  editableAmount: boolean;
  disabled: boolean;
  onChange: (draft: AgendaReceiptDraft) => void;
};

export function AgendaReceiptFields({
  draft,
  editableAmount,
  disabled,
  onChange,
}: AgendaReceiptFieldsProps) {
  const charged = parseChargedAmount(draft.amount);
  const error = charged === undefined ? chargedAmountMessage : undefined;
  const hint =
    charged === 0
      ? "Atendimento gratuito, sem forma de pagamento."
      : "Use vírgula para os centavos. Zero indica atendimento gratuito.";
  const field = useFieldControl({ error, hint });

  return (
    <>
      {editableAmount ? (
        <Field
          label="Valor cobrado"
          htmlFor={field.controlId}
          error={error}
          errorId={field.errorId}
          hint={hint}
          hintId={field.hintId}
        >
          <AffixedInput
            id={field.controlId}
            affix="R$"
            inputMode="decimal"
            value={draft.amount}
            disabled={disabled}
            aria-describedby={field.descriptionIds}
            aria-invalid={field.invalid}
            onChange={(event) =>
              onChange({ ...draft, amount: event.currentTarget.value })
            }
          />
        </Field>
      ) : charged !== undefined ? (
        <p>
          {charged > 0 ? "Valor: " : "Atendimento gratuito: "}
          {formatOfferingPrice(charged)}
        </p>
      ) : null}
      {charged !== 0 ? (
        <SelectField
          label="Forma de pagamento"
          value={draft.payment ?? ""}
          disabled={disabled}
          onChange={(event) => {
            const value = event.currentTarget.value;
            onChange({
              ...draft,
              payment: isAgendaPaymentMethod(value) ? value : undefined,
            });
          }}
          required
        >
          <option value="">Selecione</option>
          {Object.entries(agendaPaymentMethods).map(([method, label]) => (
            <option key={method} value={method}>
              {label}
            </option>
          ))}
        </SelectField>
      ) : null}
    </>
  );
}

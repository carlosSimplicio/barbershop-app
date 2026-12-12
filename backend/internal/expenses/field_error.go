package expenses

import (
	"fmt"

	"barbershop-app/backend/internal/platform/pagination"
	"barbershop-app/backend/internal/platform/ptbr"
)

// fieldError is a refusal the owner can fix in one field.
type fieldError struct {
	Field   string
	Code    string
	Message string
}

func (refusal *fieldError) Error() string {
	return "invalid expense field " + refusal.Field + ": " + refusal.Code
}

var (
	errInvalidCategoryName   = &fieldError{"name", "invalid_name", fmt.Sprintf("Informe um nome com até %d caracteres.", MaxCategoryNameCodePoints)}
	errInvalidCategoryStatus = &fieldError{"active", "invalid_status", "Informe o estado ativo da categoria."}

	errInvalidVersion      = &fieldError{"version", "invalid_version", "Consulte a versão atual da despesa."}
	errInvalidReason       = &fieldError{"reason", "invalid_reason", "Informe a justificativa."}
	errInvalidOperationKey = &fieldError{"operation_key", "invalid_operation_key", "Informe uma chave de operação válida."}
	errInvalidListStatus   = &fieldError{"status", "invalid_status", "Informe se deseja despesas previstas, pagas ou canceladas."}
	errInvalidLimit        = &fieldError{"limit", "invalid_limit", fmt.Sprintf("Informe um limite entre %d e %d.", pagination.MinLimit, pagination.MaxLimit)}
	errInvalidOffset       = &fieldError{"offset", "invalid_offset", "Informe um deslocamento válido."}
	errInvalidTimeZone     = &fieldError{"time_zone", "invalid_time_zone", "Informe um fuso horário válido."}
	errInvalidDescription  = &fieldError{"description", "invalid_description", fmt.Sprintf("Informe uma descrição com até %d caracteres.", MaxDescriptionCodePoints)}
	errInvalidAmount       = &fieldError{"amount_cents", "invalid_amount", fmt.Sprintf("Informe um valor de %s a %s.", ptbr.FormatBRL(MinAmountCents), ptbr.FormatBRL(MaxAmountCents))}
	errInvalidStatus       = &fieldError{"status", "invalid_status", "Informe se a despesa está prevista ou paga."}
	// The same refusal covers inactive, missing and foreign categories, so it never reveals which one it is.
	errCategoryUnavailable = &fieldError{"category_id", "category_unavailable", "Escolha uma categoria ativa."}
	errInvalidPlannedDate  = &fieldError{"planned_date", "invalid_date", "Informe uma data prevista válida."}
	errPastPlannedDate     = &fieldError{"planned_date", "past_planned_date", "Informe uma data prevista a partir de hoje."}
	errEarlyPlannedDate    = &fieldError{"planned_date", "early_planned_date", fmt.Sprintf("Informe uma data prevista a partir de %s.", EarliestPaidExpenseDate.Format("02/01/2006"))}
	errInvalidPaidDate     = &fieldError{"paid_date", "invalid_date", "Informe uma data de pagamento válida."}
	errPaidDateRequired    = &fieldError{"paid_date", "required", "Informe a data do pagamento."}
	errUnexpectedPaidDate  = &fieldError{"paid_date", "unexpected_paid_date", "Informe a data do pagamento somente em despesa paga."}
	errFuturePaidDate      = &fieldError{"paid_date", "future_paid_date", "Informe uma data de pagamento até hoje."}
	errEarlyPaidDate       = &fieldError{"paid_date", "early_paid_date", fmt.Sprintf("Informe uma data de pagamento a partir de %s.", EarliestPaidExpenseDate.Format("02/01/2006"))}
)

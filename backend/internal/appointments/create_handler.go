package appointments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"regexp"
	"time"

	"barbershop-app/backend/internal/catalog"
	"barbershop-app/backend/internal/clients"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/establishment"
	"barbershop-app/backend/internal/platform/httpserver"
	"barbershop-app/backend/internal/platform/ratelimit"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const maxAppointmentBodyBytes = 8 * 1024
const canonicalUUIDLength = 36

var errInvalidAppointmentRequest = errors.New("invalid public appointment request")
var bookingInstantPattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

type appointmentCreator interface {
	Create(context.Context, string, string, CreateInput) (Confirmation, error)
}

func (handler *Handler) PostAppointment(httpContext *gin.Context, slug string) {
	input, err := readAppointmentInput(httpContext)
	if err != nil {
		writeAppointmentRequestError(httpContext, err)
		return
	}
	created, err := handler.creation.Create(httpContext.Request.Context(), slug, httpContext.ClientIP(), input)
	if err != nil {
		writeCreationError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusCreated, api.PublicAppointmentConfirmation{
		Id: created.ID, StartsAt: created.StartsAt, EndsAt: created.EndsAt, TimeZone: created.TimeZone,
		PriceCents: created.Terms.PriceCents, DurationMinutes: created.Terms.DurationMinutes,
		ServiceName: created.ServiceName, ProfessionalName: created.ProfessionalName, Rescheduled: created.Rescheduled,
	})
}

func writeAppointmentRequestError(httpContext *gin.Context, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(httpContext, http.StatusRequestEntityTooLarge, "request_too_large", "A solicitação excede o tamanho aceito.")
		return
	}
	writeError(httpContext, http.StatusBadRequest, "validation_failed", "Confira os dados do agendamento e tente novamente.")
}

func readAppointmentInput(httpContext *gin.Context) (CreateInput, error) {
	mediaType, _, err := mime.ParseMediaType(httpContext.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" || httpContext.Request.URL.RawQuery != "" {
		return CreateInput{}, errInvalidAppointmentRequest
	}
	if httpContext.Request.ContentLength > maxAppointmentBodyBytes {
		return CreateInput{}, &http.MaxBytesError{Limit: maxAppointmentBodyBytes}
	}
	var fields map[string]json.RawMessage
	if err := httpserver.DecodeJSONRequest(httpContext, &fields, maxAppointmentBodyBytes); err != nil {
		return CreateInput{}, err
	}
	var input CreateInput
	var name, phone, startsAt, operationKey, serviceID, professionalID string
	// Decode exact keys and reject null even for fields where zero is a valid value.
	required := []struct {
		key         string
		destination any
	}{
		{"operation_key", &operationKey}, {"service_id", &serviceID}, {"professional_id", &professionalID},
		{"starts_at", &startsAt}, {"time_zone", &input.TimeZone}, {"name", &name}, {"phone", &phone},
		{"expected_price_cents", &input.Expected.PriceCents}, {"expected_duration_minutes", &input.Expected.DurationMinutes},
	}
	if len(fields) != len(required) {
		return CreateInput{}, errInvalidAppointmentRequest
	}
	for _, field := range required {
		value := fields[field.key]
		if bytes.Equal(value, []byte("null")) || json.Unmarshal(value, field.destination) != nil {
			return CreateInput{}, errInvalidAppointmentRequest
		}
	}
	input.OperationKey = parseBookingID(operationKey)
	input.ServiceID = parseBookingID(serviceID)
	input.ProfessionalID = parseBookingID(professionalID)
	if input.OperationKey.Version() != 4 || input.OperationKey.Variant() != uuid.RFC4122 || input.ServiceID == uuid.Nil || input.ProfessionalID == uuid.Nil ||
		input.Expected.PriceCents < catalog.MinPriceCents || input.Expected.PriceCents > catalog.MaxPriceCents ||
		input.Expected.DurationMinutes < catalog.MinDurationMinutes || input.Expected.DurationMinutes > catalog.MaxDurationMinutes ||
		!establishment.IsTimeZoneValid(input.TimeZone) || !bookingInstantPattern.MatchString(startsAt) {
		return CreateInput{}, errInvalidAppointmentRequest
	}
	input.StartsAt, err = time.Parse(time.RFC3339Nano, startsAt)
	if err != nil {
		return CreateInput{}, errInvalidAppointmentRequest
	}
	input.Client, err = clients.NormalizeIdentity(name, phone)
	if err != nil {
		return CreateInput{}, errInvalidAppointmentRequest
	}
	return input, nil
}

func parseBookingID(value string) uuid.UUID {
	if len(value) != canonicalUUIDLength {
		return uuid.Nil
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil
	}
	return id
}

func writeCreationError(httpContext *gin.Context, err error) {
	var rateError ratelimit.Error
	var termsChanged TermsChangedError
	switch {
	case errors.As(err, &rateError):
		httpserver.SetRetryAfter(httpContext, rateError.RetryAfter)
		writeError(httpContext, http.StatusTooManyRequests, "rate_limited", "Limite de tentativas atingido. Tente novamente em instantes.")
	case errors.Is(err, establishment.ErrPublicEstablishmentNotFound), errors.Is(err, ErrBookingNotFound):
		writeError(httpContext, http.StatusNotFound, "not_found", "Opção de agendamento não encontrada.")
	case errors.Is(err, errAgendaAppointmentNotFound):
		writeError(httpContext, http.StatusNotFound, "appointment_not_found", "Agendamento não encontrado.")
	case errors.Is(err, entitlements.ErrScheduleUnavailable):
		writeError(httpContext, http.StatusForbidden, "schedule_unavailable", "A agenda deste estabelecimento está indisponível.")
	case errors.Is(err, entitlements.ErrReadOnly):
		writeError(httpContext, http.StatusForbidden, "read_only", "O estabelecimento está em modo somente leitura.")
	case errors.Is(err, errAgendaForbidden):
		writeError(httpContext, http.StatusForbidden, "forbidden", "Você não pode agendar para este profissional.")
	case errors.Is(err, errAgendaStalePrincipal):
		writeError(httpContext, http.StatusUnauthorized, "authentication_required", "Entre novamente para continuar.")
	case errors.As(err, &termsChanged):
		httpContext.JSON(http.StatusConflict, api.PublicAppointmentConflictResponse{
			Code: "terms_changed", Message: "O preço ou a duração do serviço mudou. Confira os valores atuais.", RequestId: httpserver.RequestID(httpContext),
			CurrentTerms:  &api.PublicAppointmentTerms{PriceCents: termsChanged.Current.PriceCents, DurationMinutes: termsChanged.Current.DurationMinutes},
			SlotAvailable: &termsChanged.SlotAvailable,
		})
	case errors.Is(err, ErrTimeZoneChanged):
		writeError(httpContext, http.StatusConflict, "time_zone_changed", "O fuso do estabelecimento mudou. Atualize as opções e escolha um horário.")
	case errors.Is(err, ErrSlotUnavailable):
		writeError(httpContext, http.StatusConflict, "slot_unavailable", "Este horário está indisponível. Escolha outro horário.")
	case errors.Is(err, ErrNoLongerScheduled):
		writeError(httpContext, http.StatusConflict, "appointment_not_scheduled", "Este agendamento não está mais ativo. Escolha outro horário.")
	case errors.Is(err, ErrOperationConflict):
		writeError(httpContext, http.StatusConflict, "operation_conflict", "Esta tentativa já foi confirmada com outros dados.")
	default:
		slog.Error("appointment_creation_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível confirmar o agendamento.")
	}
}

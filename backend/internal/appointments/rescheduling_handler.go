package appointments

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"time"

	"barbershop-app/backend/internal/availability"
	"barbershop-app/backend/internal/catalog"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/establishment"
	"barbershop-app/backend/internal/platform/httpserver"
	"barbershop-app/backend/internal/platform/phone"
	"barbershop-app/backend/internal/platform/ratelimit"
	api "barbershop-app/backend/openapi/generated"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapitypes "github.com/oapi-codegen/runtime/types"
)

const maxReschedulingBodyBytes = 1024

// Each body must carry exactly the fields of its contract, so the expected
// counts follow the nesting of the OpenAPI request schemas.
const (
	// phone and appointment_id.
	reschedulingReservationFieldCount = 2
	// version, service_id and professional_id.
	reschedulingDestinationFieldCount = reschedulingReservationFieldCount + 3
	// date.
	reschedulingAvailabilityFieldCount = reschedulingDestinationFieldCount + 1
	// operation_key, starts_at, time_zone, expected_price_cents and expected_duration_minutes.
	reschedulingConfirmationFieldCount = reschedulingDestinationFieldCount + 5
)

var errInvalidReschedulingRequest = errors.New("invalid public rescheduling request")

func (handler *Handler) PostReschedulingOptions(httpContext *gin.Context, slug string) {
	fields, err := readReschedulingFields(httpContext, reschedulingReservationFieldCount)
	if err != nil {
		writeReschedulingError(httpContext, err)
		return
	}
	input, err := reschedulingReservationInput(fields)
	if err != nil {
		writeReschedulingError(httpContext, err)
		return
	}
	options, err := handler.rescheduling.Options(httpContext.Request.Context(), slug, httpContext.ClientIP(), input)
	if err != nil {
		writeReschedulingError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, api.PublicReschedulingOptionsResponse{
		Reservation: reschedulingReservationResponse(options.Reservation),
		Catalog:     bookingOptionsResponse(options.Catalog),
	})
}

func (handler *Handler) PostReschedulingAvailability(httpContext *gin.Context, slug string) {
	fields, err := readReschedulingFields(httpContext, reschedulingAvailabilityFieldCount)
	if err != nil {
		writeReschedulingError(httpContext, err)
		return
	}
	destination, err := readReschedulingDestination(fields)
	if err != nil {
		writeReschedulingError(httpContext, err)
		return
	}
	var rawDate string
	if err := json.Unmarshal(fields["date"], &rawDate); err != nil {
		writeReschedulingError(httpContext, errInvalidReschedulingRequest)
		return
	}
	date, err := time.Parse(time.DateOnly, rawDate)
	if err != nil || rawDate != date.Format(time.DateOnly) {
		writeReschedulingError(httpContext, errInvalidReschedulingRequest)
		return
	}
	input := ReschedulingAvailabilityInput{reschedulingDestination: destination, Date: date}
	requestContext := httpContext.Request.Context()
	var result ReschedulingAvailability
	err = handler.runAvailabilityLookup(requestContext, func(ctx context.Context) error {
		var err error
		result, err = handler.rescheduling.Availability(ctx, slug, httpContext.ClientIP(), input)
		return err
	})
	if errors.Is(requestContext.Err(), context.Canceled) {
		return
	}
	if err != nil {
		writeReschedulingError(httpContext, err)
		return
	}
	slots := make([]api.PublicAvailabilitySlot, 0, len(result.Slots))
	for _, slot := range result.Slots {
		slots = append(slots, api.PublicAvailabilitySlot{StartsAt: slot.StartsAt.UTC(), EndsAt: slot.EndsAt.UTC()})
	}
	httpContext.JSON(http.StatusOK, api.PublicReschedulingAvailabilityResponse{
		Date: openapitypes.Date{Time: date}, TimeZone: result.TimeZone, Slots: slots,
		Terms: api.PublicAppointmentTerms{PriceCents: result.Terms.PriceCents, DurationMinutes: result.Terms.DurationMinutes},
	})
}

func readReschedulingDestination(fields map[string]json.RawMessage) (reschedulingDestination, error) {
	reservation, err := reschedulingReservationInput(fields)
	if err != nil {
		return reschedulingDestination{}, err
	}
	return readReschedulingTarget(fields, reservation)
}

func readReschedulingTarget(fields map[string]json.RawMessage, reservation ReschedulingReservationInput) (reschedulingDestination, error) {
	var service, professional string
	if json.Unmarshal(fields["service_id"], &service) != nil ||
		json.Unmarshal(fields["professional_id"], &professional) != nil {
		return reschedulingDestination{}, errInvalidReschedulingRequest
	}
	version, validVersion := parseAppointmentVersion(fields["version"])
	serviceID, professionalID := parseBookingID(service), parseBookingID(professional)
	if !validVersion || serviceID == uuid.Nil || professionalID == uuid.Nil {
		return reschedulingDestination{}, errInvalidReschedulingRequest
	}
	return reschedulingDestination{
		ReschedulingReservationInput: reservation, Version: version, ServiceID: serviceID, ProfessionalID: professionalID,
	}, nil
}

func readReschedulingFields(httpContext *gin.Context, fieldCount int) (map[string]json.RawMessage, error) {
	mediaType, _, err := mime.ParseMediaType(httpContext.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" || httpContext.Request.URL.RawQuery != "" {
		return nil, errInvalidReschedulingRequest
	}
	if httpContext.Request.ContentLength > maxReschedulingBodyBytes {
		return nil, &http.MaxBytesError{Limit: maxReschedulingBodyBytes}
	}
	var fields map[string]json.RawMessage
	if err := httpserver.DecodeJSONRequest(httpContext, &fields, maxReschedulingBodyBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, err
		}
		return nil, errInvalidReschedulingRequest
	}
	if len(fields) != fieldCount {
		return nil, errInvalidReschedulingRequest
	}
	return fields, nil
}

func (handler *Handler) PostRescheduling(httpContext *gin.Context, slug string) {
	input, err := readReschedulingInput(httpContext)
	if err != nil {
		writeReschedulingError(httpContext, err)
		return
	}
	result, err := handler.rescheduling.Reschedule(httpContext.Request.Context(), slug, httpContext.ClientIP(), input)
	if err != nil {
		writeReschedulingError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, api.PublicReschedulingConfirmation{
		Reservation: reschedulingReservationResponse(result.Reservation), TimeZone: result.TimeZone,
	})
}

func readReschedulingInput(httpContext *gin.Context) (ReschedulingInput, error) {
	fields, err := readReschedulingFields(httpContext, reschedulingConfirmationFieldCount)
	if err != nil {
		return ReschedulingInput{}, err
	}
	destination, err := readReschedulingDestination(fields)
	if err != nil {
		return ReschedulingInput{}, err
	}
	return readReschedulingConfirmationFields(fields, destination)
}

func readReschedulingConfirmationFields(fields map[string]json.RawMessage, destination reschedulingDestination) (ReschedulingInput, error) {
	var operationKey, startsAt, timeZone string
	var price, duration *int32
	if json.Unmarshal(fields["operation_key"], &operationKey) != nil ||
		json.Unmarshal(fields["starts_at"], &startsAt) != nil ||
		json.Unmarshal(fields["time_zone"], &timeZone) != nil ||
		json.Unmarshal(fields["expected_price_cents"], &price) != nil ||
		json.Unmarshal(fields["expected_duration_minutes"], &duration) != nil {
		return ReschedulingInput{}, errInvalidReschedulingRequest
	}
	key := parseBookingID(operationKey)
	if key.Version() != 4 || key.Variant() != uuid.RFC4122 ||
		price == nil || *price < catalog.MinPriceCents || *price > catalog.MaxPriceCents ||
		duration == nil || *duration < catalog.MinDurationMinutes || *duration > catalog.MaxDurationMinutes ||
		!establishment.IsTimeZoneValid(timeZone) || !bookingInstantPattern.MatchString(startsAt) {
		return ReschedulingInput{}, errInvalidReschedulingRequest
	}
	start, err := time.Parse(time.RFC3339Nano, startsAt)
	if err != nil {
		return ReschedulingInput{}, errInvalidReschedulingRequest
	}
	return ReschedulingInput{
		reschedulingDestination: destination, OperationKey: key, StartsAt: start.UTC(), TimeZone: timeZone,
		Expected: BookingTerms{PriceCents: *price, DurationMinutes: *duration},
	}, nil
}

func reschedulingReservationInput(fields map[string]json.RawMessage) (ReschedulingReservationInput, error) {
	var rawPhone, rawID string
	if json.Unmarshal(fields["phone"], &rawPhone) != nil || json.Unmarshal(fields["appointment_id"], &rawID) != nil {
		return ReschedulingReservationInput{}, errInvalidReschedulingRequest
	}
	normalizedPhone, ok := phone.NormalizeBrazilian(rawPhone)
	appointmentID := parseBookingID(rawID)
	if !ok || appointmentID == uuid.Nil {
		return ReschedulingReservationInput{}, errInvalidReschedulingRequest
	}
	return ReschedulingReservationInput{AppointmentID: appointmentID, NormalizedPhone: normalizedPhone}, nil
}

func reschedulingReservationResponse(reservation ReschedulingReservation) api.PublicReschedulingReservation {
	return api.PublicReschedulingReservation{
		Id: reservation.ID, Version: strconv.FormatInt(reservation.Version, 10),
		ServiceId: reservation.ServiceID, ServiceName: reservation.ServiceName,
		ProfessionalId: reservation.ProfessionalID, ProfessionalName: reservation.ProfessionalName,
		StartsAt: reservation.StartsAt, EndsAt: reservation.EndsAt,
		PriceCents: reservation.PriceCents, DurationMinutes: reservation.DurationMinutes,
	}
}

func writeReschedulingError(httpContext *gin.Context, err error) {
	var tooLarge *http.MaxBytesError
	var limited ratelimit.Error
	var termsChanged TermsChangedError
	switch {
	case errors.As(err, &tooLarge):
		writeError(httpContext, http.StatusRequestEntityTooLarge, "request_too_large", "A solicitação excede o tamanho aceito.")
	case errors.Is(err, errInvalidReschedulingRequest):
		writeError(httpContext, http.StatusBadRequest, "validation_failed", "Confira os dados da reserva e tente novamente.")
	case errors.As(err, &limited):
		httpserver.SetRetryAfter(httpContext, limited.RetryAfter)
		writeError(httpContext, http.StatusTooManyRequests, "rate_limited", "Limite de tentativas atingido. Aguarde e tente novamente.")
	case errors.Is(err, entitlements.ErrScheduleUnavailable):
		writeError(httpContext, http.StatusForbidden, "schedule_unavailable", "A agenda deste estabelecimento está indisponível.")
	case errors.Is(err, establishment.ErrPublicEstablishmentNotFound), errors.Is(err, errReschedulingNotFound):
		writeError(httpContext, http.StatusNotFound, "not_found", "A reserva está indisponível para reagendamento.")
	case errors.Is(err, errReschedulingDeadlinePassed):
		writeError(httpContext, http.StatusConflict, "rescheduling_deadline_passed", "O prazo para reagendar esta reserva terminou.")
	case errors.Is(err, errReschedulingVersionChanged):
		writeError(httpContext, http.StatusConflict, "appointment_changed", "A reserva mudou. Consulte seus agendamentos novamente.")
	case errors.As(err, &termsChanged):
		httpContext.JSON(http.StatusConflict, api.PublicReschedulingConflictResponse{
			Code: "terms_changed", Message: "O preço ou a duração do serviço mudou. Confira os valores atuais.", RequestId: httpserver.RequestID(httpContext),
			CurrentTerms:  &api.PublicAppointmentTerms{PriceCents: termsChanged.Current.PriceCents, DurationMinutes: termsChanged.Current.DurationMinutes},
			SlotAvailable: &termsChanged.SlotAvailable,
		})
	case errors.Is(err, ErrTimeZoneChanged):
		writeError(httpContext, http.StatusConflict, "time_zone_changed", "O fuso do estabelecimento mudou. Consulte os agendamentos novamente.")
	case errors.Is(err, ErrSlotUnavailable):
		writeError(httpContext, http.StatusConflict, "slot_unavailable", "Este horário está indisponível. Escolha outro horário.")
	case errors.Is(err, ErrOperationConflict):
		writeError(httpContext, http.StatusConflict, "operation_conflict", "Esta tentativa já foi confirmada com outros dados.")
	case errors.Is(err, errReschedulingUnchanged):
		writeError(httpContext, http.StatusConflict, "appointment_unchanged", "Altere o serviço, o profissional ou o horário para reagendar.")
	case errors.Is(err, availability.ErrLookupBusy), errors.Is(err, context.DeadlineExceeded):
		writeError(httpContext, http.StatusServiceUnavailable, "availability_busy", "A consulta de horários está temporariamente indisponível. Tente novamente em instantes.")
	default:
		slog.Error("appointment_rescheduling_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível acessar o reagendamento.")
	}
}

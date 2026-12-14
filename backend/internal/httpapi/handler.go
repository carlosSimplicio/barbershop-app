package httpapi

import (
	"barbershop-app/backend/internal/appointments"
	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/availability"
	"barbershop-app/backend/internal/catalog"
	"barbershop-app/backend/internal/establishment"
	"barbershop-app/backend/internal/expenses"
	"barbershop-app/backend/internal/finance"
	"barbershop-app/backend/internal/health"
	"barbershop-app/backend/internal/onboarding"
	"barbershop-app/backend/internal/professionals"
	"barbershop-app/backend/internal/professionals/blocks"
	"barbershop-app/backend/internal/professionals/offerings"
	"barbershop-app/backend/internal/professionals/schedule"
	"barbershop-app/backend/internal/subscriptions"
	api "barbershop-app/backend/openapi/generated"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Handler struct {
	agenda               *appointments.AgendaHandler
	appointments         *appointments.Handler
	availability         *availability.Handler
	scheduleBlocks       *blocks.Handler
	professionalServices *offerings.Handler
	professionalSchedule *schedule.Handler
	catalog              *catalog.Handler
	health               *health.Handler
	authentication       *auth.Handler
	onboarding           *onboarding.Handler
	establishment        *establishment.Handler
	expenses             *expenses.Handler
	finance              *finance.Handler
	professionals        *professionals.Handler
	subscriptions        *subscriptions.Handler
}

func NewHandler(healthHandler *health.Handler, authenticationHandler *auth.Handler, onboardingHandler *onboarding.Handler, establishmentHandler *establishment.Handler, professionalsHandler *professionals.Handler, catalogHandler *catalog.Handler, professionalServicesHandler *offerings.Handler, professionalScheduleHandler *schedule.Handler, scheduleBlocksHandler *blocks.Handler, availabilityHandler *availability.Handler, appointmentsHandler *appointments.Handler, agendaHandler *appointments.AgendaHandler, financeHandler *finance.Handler, expensesHandler *expenses.Handler, subscriptionHandler *subscriptions.Handler) *Handler {
	return &Handler{
		health:               healthHandler,
		authentication:       authenticationHandler,
		onboarding:           onboardingHandler,
		establishment:        establishmentHandler,
		professionals:        professionalsHandler,
		catalog:              catalogHandler,
		professionalServices: professionalServicesHandler,
		professionalSchedule: professionalScheduleHandler,
		scheduleBlocks:       scheduleBlocksHandler,
		availability:         availabilityHandler,
		appointments:         appointmentsHandler,
		agenda:               agendaHandler,
		finance:              financeHandler,
		expenses:             expensesHandler,
		subscriptions:        subscriptionHandler,
	}
}

func (handler *Handler) GetHealth(httpContext *gin.Context) {
	handler.health.GetHealth(httpContext)
}

func (handler *Handler) PostAuthLogin(httpContext *gin.Context) {
	handler.authentication.PostAuthLogin(httpContext)
}

func (handler *Handler) PostAuthPasswordRecovery(httpContext *gin.Context) {
	handler.authentication.PostAuthPasswordRecovery(httpContext)
}

func (handler *Handler) PostAuthPasswordRecoveryVerify(httpContext *gin.Context) {
	handler.authentication.PostAuthPasswordRecoveryVerify(httpContext)
}

func (handler *Handler) PostAuthRegister(httpContext *gin.Context) {
	handler.onboarding.PostAuthRegister(httpContext)
}

func (handler *Handler) PostAuthEmailConfirmation(httpContext *gin.Context) {
	handler.onboarding.PostAuthEmailConfirmation(httpContext)
}

func (handler *Handler) PostAuthEmailConfirmationVerify(httpContext *gin.Context) {
	handler.onboarding.PostAuthEmailConfirmationVerify(httpContext)
}

func (handler *Handler) PostAuthLogout(httpContext *gin.Context) {
	handler.authentication.PostAuthLogout(httpContext)
}

func (handler *Handler) GetAuthMe(httpContext *gin.Context) {
	handler.authentication.GetAuthMe(httpContext)
}

func (handler *Handler) PostAuthPasswordChange(httpContext *gin.Context) {
	handler.authentication.PostAuthPasswordChange(httpContext)
}

func (handler *Handler) GetEstablishment(httpContext *gin.Context) {
	handler.establishment.GetEstablishment(httpContext)
}

func (handler *Handler) GetEstablishmentSettings(httpContext *gin.Context) {
	handler.establishment.GetEstablishmentSettings(httpContext)
}

func (handler *Handler) PatchEstablishmentSettings(httpContext *gin.Context) {
	handler.establishment.PatchEstablishmentSettings(httpContext)
}

func (handler *Handler) PutEstablishmentLogo(httpContext *gin.Context) {
	handler.establishment.PutEstablishmentLogo(httpContext)
}

func (handler *Handler) GetPublicEstablishmentAvailability(httpContext *gin.Context, slug string) {
	handler.availability.Get(httpContext, slug)
}

func (handler *Handler) GetAppointments(httpContext *gin.Context, parameters api.GetAppointmentsParams) {
	handler.agenda.GetAppointments(httpContext, parameters)
}

func (handler *Handler) PostOperationalAppointment(httpContext *gin.Context) {
	handler.agenda.PostAppointment(httpContext)
}

func (handler *Handler) GetOperationalBookingOptions(httpContext *gin.Context) {
	handler.agenda.GetOptions(httpContext)
}

func (handler *Handler) GetOperationalAvailability(httpContext *gin.Context, parameters api.GetOperationalAvailabilityParams) {
	handler.agenda.GetAvailability(httpContext, parameters)
}

func (handler *Handler) PostOperationalRescheduling(httpContext *gin.Context, appointmentID uuid.UUID) {
	handler.agenda.PostRescheduling(httpContext, appointmentID)
}

func (handler *Handler) PostOperationalCancellation(httpContext *gin.Context, appointmentID uuid.UUID) {
	handler.agenda.PostCancellation(httpContext, appointmentID)
}

func (handler *Handler) PostOperationalNoShow(httpContext *gin.Context, appointmentID uuid.UUID) {
	handler.agenda.PostNoShow(httpContext, appointmentID)
}

func (handler *Handler) PostOperationalCompletion(httpContext *gin.Context, appointmentID uuid.UUID) {
	handler.agenda.PostCompletion(httpContext, appointmentID)
}

func (handler *Handler) PostOperationalStateCorrection(httpContext *gin.Context, appointmentID uuid.UUID) {
	handler.agenda.PostStateCorrection(httpContext, appointmentID)
}

func (handler *Handler) PostOperationalCompletionCorrection(httpContext *gin.Context, appointmentID uuid.UUID) {
	handler.agenda.PostCompletionCorrection(httpContext, appointmentID)
}

func (handler *Handler) PostOperationalCompletionVoid(httpContext *gin.Context, appointmentID uuid.UUID) {
	handler.agenda.PostCompletionVoid(httpContext, appointmentID)
}

func (handler *Handler) GetOperationalAppointmentHistory(httpContext *gin.Context, appointmentID uuid.UUID, parameters api.GetOperationalAppointmentHistoryParams) {
	handler.agenda.GetHistory(httpContext, appointmentID, parameters)
}

func (handler *Handler) GetOperationalAgendaAlerts(httpContext *gin.Context, parameters api.GetOperationalAgendaAlertsParams) {
	handler.agenda.GetAlerts(httpContext, parameters)
}

func (handler *Handler) PostWalkIn(httpContext *gin.Context) {
	handler.agenda.PostWalkIn(httpContext)
}

func (handler *Handler) PostWalkInCorrection(httpContext *gin.Context, walkInID uuid.UUID) {
	handler.agenda.PostWalkInCorrection(httpContext, walkInID)
}

func (handler *Handler) PostWalkInVoid(httpContext *gin.Context, walkInID uuid.UUID) {
	handler.agenda.PostWalkInVoid(httpContext, walkInID)
}

func (handler *Handler) GetWalkInHistory(httpContext *gin.Context, walkInID uuid.UUID, parameters api.GetWalkInHistoryParams) {
	handler.agenda.GetWalkInHistory(httpContext, walkInID, parameters)
}

func (handler *Handler) GetFinancialDashboard(httpContext *gin.Context) {
	handler.finance.GetFinancialDashboard(httpContext)
}

func (handler *Handler) GetSubscriptionPlans(httpContext *gin.Context) {
	handler.subscriptions.GetSubscriptionPlans(httpContext)
}

func (handler *Handler) PostSubscription(httpContext *gin.Context) {
	handler.subscriptions.PostSubscription(httpContext)
}

func (handler *Handler) GetSubscription(httpContext *gin.Context) {
	handler.subscriptions.GetSubscription(httpContext)
}

func (handler *Handler) PutSubscriptionAutoRenewal(httpContext *gin.Context, subscriptionID uuid.UUID) {
	handler.subscriptions.PutSubscriptionAutoRenewal(httpContext, subscriptionID)
}

func (handler *Handler) GetServiceRecords(httpContext *gin.Context, parameters api.GetServiceRecordsParams) {
	handler.finance.GetServiceRecords(httpContext, parameters)
}

func (handler *Handler) GetPublicBookingOptions(httpContext *gin.Context, slug string) {
	handler.appointments.GetOptions(httpContext, slug)
}

func (handler *Handler) PostPublicAppointment(httpContext *gin.Context, slug string) {
	handler.appointments.PostAppointment(httpContext, slug)
}

func (handler *Handler) PostPublicAppointmentLookup(httpContext *gin.Context, slug string) {
	handler.appointments.PostLookup(httpContext, slug)
}

func (handler *Handler) PostPublicAppointmentCancellation(httpContext *gin.Context, slug string) {
	handler.appointments.PostCancellation(httpContext, slug)
}

func (handler *Handler) PostPublicReschedulingOptions(httpContext *gin.Context, slug string) {
	handler.appointments.PostReschedulingOptions(httpContext, slug)
}

func (handler *Handler) PostPublicReschedulingAvailability(httpContext *gin.Context, slug string) {
	handler.appointments.PostReschedulingAvailability(httpContext, slug)
}

func (handler *Handler) PostPublicRescheduling(httpContext *gin.Context, slug string) {
	handler.appointments.PostRescheduling(httpContext, slug)
}

func (handler *Handler) GetPublicEstablishmentLogo(httpContext *gin.Context, slug string, _ api.GetPublicEstablishmentLogoParams) {
	handler.establishment.GetPublicEstablishmentLogo(httpContext, slug)
}

func (handler *Handler) GetPublicEstablishment(httpContext *gin.Context, slug string) {
	handler.establishment.GetPublicEstablishment(httpContext, slug)
}

func (handler *Handler) PostProfessionals(httpContext *gin.Context) {
	handler.professionals.PostProfessionals(httpContext)
}

func (handler *Handler) GetProfessionals(httpContext *gin.Context, parameters api.GetProfessionalsParams) {
	handler.professionals.GetProfessionals(httpContext, parameters)
}

func (handler *Handler) PostServices(httpContext *gin.Context) {
	handler.catalog.PostServices(httpContext)
}

func (handler *Handler) GetServices(httpContext *gin.Context, parameters api.GetServicesParams) {
	handler.catalog.GetServices(httpContext, parameters)
}

func (handler *Handler) GetService(httpContext *gin.Context, offeringID uuid.UUID) {
	handler.catalog.GetService(httpContext, offeringID)
}

func (handler *Handler) GetServiceDeactivationImpact(httpContext *gin.Context, offeringID uuid.UUID) {
	handler.catalog.GetServiceDeactivationImpact(httpContext, offeringID)
}

func (handler *Handler) PatchService(httpContext *gin.Context, offeringID uuid.UUID) {
	handler.catalog.PatchService(httpContext, offeringID)
}

func (handler *Handler) PutServiceStatus(httpContext *gin.Context, offeringID uuid.UUID) {
	handler.catalog.PutServiceStatus(httpContext, offeringID)
}

func (handler *Handler) GetProfessional(httpContext *gin.Context, professionalID uuid.UUID) {
	handler.professionals.GetProfessional(httpContext, professionalID)
}

func (handler *Handler) PatchProfessional(httpContext *gin.Context, professionalID uuid.UUID) {
	handler.professionals.PatchProfessional(httpContext, professionalID)
}

func (handler *Handler) GetProfessionalDeactivationImpact(httpContext *gin.Context, professionalID uuid.UUID) {
	handler.professionals.GetProfessionalDeactivationImpact(httpContext, professionalID)
}

func (handler *Handler) PostProfessionalDeactivation(httpContext *gin.Context, professionalID uuid.UUID) {
	handler.professionals.PostProfessionalDeactivation(httpContext, professionalID)
}

func (handler *Handler) PostProfessionalReactivation(httpContext *gin.Context, professionalID uuid.UUID) {
	handler.professionals.PostProfessionalReactivation(httpContext, professionalID)
}

func (handler *Handler) GetProfessionalCommission(httpContext *gin.Context, professionalID uuid.UUID) {
	handler.professionals.GetProfessionalCommission(httpContext, professionalID)
}

func (handler *Handler) PutProfessionalCommission(httpContext *gin.Context, professionalID uuid.UUID) {
	handler.professionals.PutProfessionalCommission(httpContext, professionalID)
}

func (handler *Handler) GetProfessionalServices(httpContext *gin.Context, professionalID uuid.UUID, parameters api.GetProfessionalServicesParams) {
	handler.professionalServices.GetProfessionalServices(httpContext, professionalID, parameters)
}

func (handler *Handler) PutProfessionalService(httpContext *gin.Context, professionalID, offeringID uuid.UUID) {
	handler.professionalServices.PutProfessionalService(httpContext, professionalID, offeringID)
}

func (handler *Handler) GetProfessionalServiceCommission(httpContext *gin.Context, professionalID, offeringID uuid.UUID) {
	handler.professionalServices.GetProfessionalServiceCommission(httpContext, professionalID, offeringID)
}

func (handler *Handler) PutProfessionalServiceCommission(httpContext *gin.Context, professionalID, offeringID uuid.UUID) {
	handler.professionalServices.PutProfessionalServiceCommission(httpContext, professionalID, offeringID)
}

func (handler *Handler) GetProfessionalWeeklySchedule(httpContext *gin.Context, professionalID uuid.UUID) {
	handler.professionalSchedule.GetProfessionalWeeklySchedule(httpContext, professionalID)
}

func (handler *Handler) PutProfessionalWeeklySchedule(httpContext *gin.Context, professionalID uuid.UUID) {
	handler.professionalSchedule.PutProfessionalWeeklySchedule(httpContext, professionalID)
}

func (handler *Handler) GetProfessionalScheduleBlocks(httpContext *gin.Context, professionalID uuid.UUID, parameters api.GetProfessionalScheduleBlocksParams) {
	handler.scheduleBlocks.GetProfessionalScheduleBlocks(httpContext, professionalID, parameters)
}

func (handler *Handler) PostProfessionalScheduleBlock(httpContext *gin.Context, professionalID uuid.UUID) {
	handler.scheduleBlocks.PostProfessionalScheduleBlock(httpContext, professionalID)
}

func (handler *Handler) PatchProfessionalScheduleBlock(httpContext *gin.Context, professionalID, blockID uuid.UUID) {
	handler.scheduleBlocks.PatchProfessionalScheduleBlock(httpContext, professionalID, blockID)
}

func (handler *Handler) PostProfessionalScheduleBlockCancellation(httpContext *gin.Context, professionalID, blockID uuid.UUID) {
	handler.scheduleBlocks.PostProfessionalScheduleBlockCancellation(httpContext, professionalID, blockID)
}

func (handler *Handler) GetExpenseCategories(httpContext *gin.Context) {
	handler.expenses.GetExpenseCategories(httpContext)
}

func (handler *Handler) PostExpenseCategory(httpContext *gin.Context) {
	handler.expenses.PostExpenseCategory(httpContext)
}

func (handler *Handler) PatchExpenseCategory(httpContext *gin.Context, categoryID uuid.UUID) {
	handler.expenses.PatchExpenseCategory(httpContext, categoryID)
}

func (handler *Handler) PostExpense(httpContext *gin.Context) {
	handler.expenses.PostExpense(httpContext)
}

func (handler *Handler) GetExpenses(httpContext *gin.Context, parameters api.GetExpensesParams) {
	handler.expenses.GetExpenses(httpContext, parameters)
}

func (handler *Handler) PostExpensePayment(httpContext *gin.Context, expenseID uuid.UUID) {
	handler.expenses.PostExpensePayment(httpContext, expenseID)
}

func (handler *Handler) PostExpensePaymentReversal(httpContext *gin.Context, expenseID uuid.UUID) {
	handler.expenses.PostExpensePaymentReversal(httpContext, expenseID)
}

func (handler *Handler) PatchExpense(httpContext *gin.Context, expenseID uuid.UUID) {
	handler.expenses.PatchExpense(httpContext, expenseID)
}

func (handler *Handler) PostExpenseCancellation(httpContext *gin.Context, expenseID uuid.UUID) {
	handler.expenses.PostExpenseCancellation(httpContext, expenseID)
}

func (handler *Handler) GetExpenseHistory(httpContext *gin.Context, expenseID uuid.UUID, parameters api.GetExpenseHistoryParams) {
	handler.expenses.GetExpenseHistory(httpContext, expenseID, parameters)
}

package appointments

import (
	"context"
	"errors"
	"fmt"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/establishment"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (store *PostgresStore) cancelPublicAppointment(ctx context.Context, slug string, input CancellationInput, requireAccess scheduleAccessCheck) error {
	return pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		resolver := establishment.NewPublicEstablishmentResolver(establishment.NewPostgresPublicEstablishmentStore(tx))
		tenant, deadline, err := lockPublicCancellationEstablishment(ctx, queries, resolver, slug)
		if err != nil {
			return err
		}
		accessStore := entitlements.NewPostgresStore(tx)
		if _, err := requireAccess(ctx, tenant.String(), accessStore); err != nil {
			return err
		}
		appointment, err := queries.LockPublicAppointmentForCancellation(ctx, db.LockPublicAppointmentForCancellationParams{
			EstablishmentID: dbUUID(tenant), AppointmentID: dbUUID(input.AppointmentID), NormalizedPhone: input.NormalizedPhone,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return errPublicCancellationNotFound
		}
		if err != nil {
			return fmt.Errorf("lock public appointment for cancellation: %w", err)
		}
		now, err := requireAccess(ctx, tenant.String(), accessStore)
		if err != nil {
			return err
		}
		alreadyCanceled := appointment.State == "canceled"
		if alreadyCanceled {
			// A new statement sees the audit committed by the writer we may have waited for.
			if err := confirmPublicCancellation(ctx, queries, tenant, input.AppointmentID, uuid.UUID(appointment.ClientID.Bytes), appointment.ScheduleVersion); err != nil {
				return err
			}
		} else if appointment.State != "scheduled" {
			return errPublicCancellationNotFound
		}
		if appointment.ScheduleVersion != input.Version {
			return errCancellationVersionChanged
		}
		if alreadyCanceled {
			return nil
		}
		if err := checkCancellationWindow(appointment.StartsAt.Time, now, deadline); err != nil {
			return err
		}
		written, err := queries.CancelPublicAppointment(ctx, db.CancelPublicAppointmentParams{
			EstablishmentID: dbUUID(tenant), AppointmentID: dbUUID(input.AppointmentID), ChangedAt: dbTime(now),
		})
		if err != nil {
			return fmt.Errorf("cancel public appointment and record history: %w", err)
		}
		if written != 1 {
			return fmt.Errorf("expected one public cancellation audit, wrote %d", written)
		}
		return nil
	})
}

func lockPublicCancellationEstablishment(ctx context.Context, queries *db.Queries, resolver *establishment.PublicEstablishmentResolver, slug string) (uuid.UUID, int32, error) {
	profile, err := resolver.Resolve(ctx, slug)
	if err != nil {
		return uuid.Nil, 0, err
	}
	tenant, err := uuid.Parse(profile.ID)
	if err != nil {
		return uuid.Nil, 0, fmt.Errorf("parse public cancellation establishment ID: %w", err)
	}
	// Lock settings and publication before the appointment, in the same order as block writes.
	deadline, err := queries.LockEstablishmentForPublicCancellation(ctx, dbUUID(tenant))
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, 0, errPublicCancellationNotFound
	}
	if err != nil {
		return uuid.Nil, 0, fmt.Errorf("lock public cancellation establishment: %w", err)
	}
	current, err := resolver.Resolve(ctx, slug)
	if err != nil {
		return uuid.Nil, 0, err
	}
	if current.ID != profile.ID {
		return uuid.Nil, 0, errPublicCancellationNotFound
	}
	return tenant, deadline.Int32, nil
}

func confirmPublicCancellation(ctx context.Context, queries *db.Queries, tenant, appointmentID, clientID uuid.UUID, version int64) error {
	confirmed, err := queries.HasPublicAppointmentCancellation(ctx, db.HasPublicAppointmentCancellationParams{
		EstablishmentID: dbUUID(tenant), AppointmentID: dbUUID(appointmentID), ClientID: dbUUID(clientID), ScheduleVersion: version,
	})
	if err != nil {
		return fmt.Errorf("read public cancellation history: %w", err)
	}
	if !confirmed {
		return errPublicCancellationNotFound
	}
	return nil
}

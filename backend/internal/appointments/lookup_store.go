package appointments

import (
	"context"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/establishment"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (store *PostgresStore) readLookup(ctx context.Context, slug, normalizedPhone string, after lookupPosition, now func() time.Time) (lookupPage, error) {
	var page lookupPage
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		resolver := establishment.NewPublicEstablishmentResolver(establishment.NewPostgresPublicEstablishmentStore(tx))
		profile, err := resolver.Resolve(ctx, slug)
		if err != nil {
			return err
		}
		tenant, err := uuid.Parse(profile.ID)
		if err != nil {
			return fmt.Errorf("parse lookup establishment ID: %w", err)
		}
		reference := now().UTC()
		if after.startsAt.IsZero() {
			after.startsAt = reference
		}
		rows, err := db.New(tx).ListPublicAppointmentLookup(ctx, db.ListPublicAppointmentLookupParams{
			EstablishmentID: pgtype.UUID{Bytes: tenant, Valid: true},
			NormalizedPhone: normalizedPhone,
			ReferenceTime:   pgtype.Timestamptz{Time: reference, Valid: true},
			CursorStart:     pgtype.Timestamptz{Time: after.startsAt, Valid: true},
			CursorID:        pgtype.UUID{Bytes: after.id, Valid: true},
			PageSize:        lookupPageSize + 1,
		})
		if err != nil {
			return fmt.Errorf("read public appointment lookup: %w", err)
		}

		page.timeZone = profile.TimeZone
		page.appointments = make([]lookupItem, 0, len(rows))
		for _, row := range rows {
			page.appointments = append(page.appointments, lookupItem{
				id: row.ID.Bytes, version: row.ScheduleVersion, startsAt: row.StartsAt.Time.UTC(),
				serviceName: row.ServiceName, professionalName: row.ProfessionalName,
			})
		}
		return nil
	})
	return page, err
}

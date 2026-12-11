package clients

import (
	"context"
	"errors"

	db "barbershop-app/backend/db/generated"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// FindOrCreate uses the caller's Read Committed transaction when creating a reservation or walk-in.
func FindOrCreate(ctx context.Context, queries *db.Queries, establishmentID pgtype.UUID, identity Identity) (pgtype.UUID, error) {
	id, err := queries.InsertClientIfAbsent(ctx, db.InsertClientIfAbsentParams{
		EstablishmentID: establishmentID,
		Name:            identity.Name,
		NormalizedPhone: identity.Phone,
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	// A separate statement sees a competing insert that committed while our insert waited.
	return queries.GetClientIDByPhone(ctx, db.GetClientIDByPhoneParams{
		EstablishmentID: establishmentID,
		NormalizedPhone: identity.Phone,
	})
}

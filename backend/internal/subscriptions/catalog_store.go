package subscriptions

import (
	"context"

	db "barbershop-app/backend/db/generated"
)

type CatalogStore struct {
	queries *db.Queries
}

func NewCatalogStore(executor db.DBTX) *CatalogStore {
	return &CatalogStore{queries: db.New(executor)}
}

func (store *CatalogStore) list(ctx context.Context) ([]catalogOption, error) {
	rows, err := store.queries.ListCurrentSubscriptionPrices(ctx)
	if err != nil {
		return nil, err
	}
	options := make([]catalogOption, 0, len(rows))
	for _, row := range rows {
		options = append(options, catalogOption{
			PlanID: row.PlanID.Bytes, PlanName: row.PlanName, PriceID: row.PriceID.Bytes,
			IntervalMonths: row.IntervalMonths, Currency: row.Currency, AmountCents: row.AmountCents,
		})
	}
	return options, nil
}

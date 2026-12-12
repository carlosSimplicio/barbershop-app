package expenses

import (
	"context"
	"errors"
	"fmt"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const categoryNameConstraint = "expense_categories_name_key"

type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

func dbUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func (store *PostgresStore) defaultCategories(ctx context.Context) ([]category, error) {
	rows, err := db.New(store.pool).ListExpenseDefaultCategories(ctx)
	if err != nil {
		return nil, fmt.Errorf("list default expense categories: %w", err)
	}
	categories := make([]category, 0, len(rows))
	for _, row := range rows {
		categories = append(categories, category{DefaultCode: row.Code, Name: row.Name, Active: true})
	}
	return categories, nil
}

func (store *PostgresStore) customCategories(ctx context.Context, tenant uuid.UUID) ([]category, error) {
	rows, err := db.New(store.pool).ListExpenseCategories(ctx, dbUUID(tenant))
	if err != nil {
		return nil, fmt.Errorf("list expense categories: %w", err)
	}
	categories := make([]category, 0, len(rows))
	for _, row := range rows {
		categories = append(categories, category{ID: row.ID.Bytes, Name: row.Name, Active: row.Active})
	}
	return categories, nil
}

func (store *PostgresStore) createCategory(ctx context.Context, tenant uuid.UUID, name categoryName) (category, error) {
	row, err := db.New(store.pool).CreateExpenseCategory(ctx, db.CreateExpenseCategoryParams{
		EstablishmentID: dbUUID(tenant), Name: name.Display, NameKey: name.Key,
	})
	if err != nil {
		return category{}, categoryWriteError("create", err)
	}
	return category{ID: row.ID.Bytes, Name: row.Name, Active: row.Active}, nil
}

func (store *PostgresStore) updateCategory(ctx context.Context, tenant, id uuid.UUID, name *categoryName, active *bool) (category, error) {
	parameters := db.UpdateExpenseCategoryParams{ID: dbUUID(id), EstablishmentID: dbUUID(tenant)}
	if name != nil {
		parameters.Name = pgtype.Text{String: name.Display, Valid: true}
		parameters.NameKey = pgtype.Text{String: name.Key, Valid: true}
	}
	if active != nil {
		parameters.Active = pgtype.Bool{Bool: *active, Valid: true}
	}
	row, err := db.New(store.pool).UpdateExpenseCategory(ctx, parameters)
	if errors.Is(err, pgx.ErrNoRows) {
		return category{}, errCategoryNotFound
	}
	if err != nil {
		return category{}, categoryWriteError("update", err)
	}
	return category{ID: row.ID.Bytes, Name: row.Name, Active: row.Active}, nil
}

func categoryWriteError(operation string, err error) error {
	var databaseError *pgconn.PgError
	if errors.As(err, &databaseError) && databaseError.ConstraintName == categoryNameConstraint {
		return errCategoryNameUnavailable
	}
	return fmt.Errorf("%s expense category: %w", operation, err)
}

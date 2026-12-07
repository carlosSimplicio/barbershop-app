//go:build integration

package integration_test

import (
	"context"
	"testing"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/clients"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestClientIdentityPreservesNameAcrossConcurrentReservationsAndIsolatesTenants(t *testing.T) {
	resetDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	firstTenant, otherTenant := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{firstTenant, otherTenant} {
		if _, err := integrationPool.Exec(ctx, `INSERT INTO establishments (id, name, slug, time_zone) VALUES ($1, 'Loja de teste', $2, 'America/Sao_Paulo')`, tenant, tenant.String()); err != nil {
			t.Fatal(err)
		}
	}
	const phone = "+551100000000"
	findClient := func(queries *db.Queries, tenant uuid.UUID, name, inputPhone string) (pgtype.UUID, error) {
		identity, err := clients.NormalizeIdentity(name, inputPhone)
		if err != nil {
			return pgtype.UUID{}, err
		}
		return clients.FindOrCreate(ctx, queries, pgtype.UUID{Bytes: tenant, Valid: true}, identity)
	}
	firstTx, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer firstTx.Rollback(context.Background())
	firstID, err := findClient(db.New(firstTx), firstTenant, " Primeiro nome ", "(11) 0000-0000")
	if err != nil {
		t.Fatal(err)
	}
	otherID, err := findClient(db.New(integrationPool), otherTenant, "Outro cadastro", phone)
	if err != nil {
		t.Fatal(err)
	}
	if otherID == firstID || uuid.UUID(firstID.Bytes).Version() != 4 || uuid.UUID(otherID.Bytes).Version() != 4 {
		t.Fatal("expected distinct random client IDs")
	}
	secondTx, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		id  pgtype.UUID
		err error
	}
	completed := make(chan result, 1)
	go func() {
		defer secondTx.Rollback(context.Background())
		id, err := findClient(db.New(secondTx), firstTenant, "Outro nome", phone)
		if err == nil {
			err = secondTx.Commit(ctx)
		}
		completed <- result{id: id, err: err}
	}()
	waitForBlockedDatabaseQuery(t, ctx, "InsertClientIfAbsent")
	if err := firstTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case second := <-completed:
		if second.err != nil || second.id != firstID {
			t.Fatalf("concurrent request did not retrieve the original client: %v", second.err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	var count int
	var name string
	if err := integrationPool.QueryRow(ctx, `SELECT count(*), min(name) FROM clients WHERE establishment_id = $1 AND normalized_phone = $2`, firstTenant, phone).Scan(&count, &name); err != nil {
		t.Fatal(err)
	}
	if count != 1 || name != "Primeiro nome" {
		t.Fatal("concurrent request did not preserve the original client and name")
	}
}

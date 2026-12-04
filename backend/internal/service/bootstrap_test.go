package service_test

import (
	"errors"
	"sync"
	"testing"

	"midr/backend/internal/domain"
	"midr/backend/internal/repository"
	"midr/backend/internal/service"
	"midr/backend/internal/testdb"
	"midr/backend/migrations"
)

func TestBootstrapCreatesExactlyOneOwner(t *testing.T) {
	database := testdb.Open(t)
	if err := migrations.Apply(t.Context(), database); err != nil {
		t.Fatal(err)
	}
	store := repository.NewIdentity(database)
	const password = "local synthetic passphrase"
	var workers sync.WaitGroup
	results := make(chan error, 2)
	for _, email := range []string{" Owner@Example.Test ", "owner@example.test"} {
		workers.Go(func() { results <- service.Bootstrap(t.Context(), store, " MIDR ", email, password) })
	}
	workers.Wait()
	close(results)
	var successes, conflicts int
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, domain.ErrConflict):
			conflicts++
		default:
			t.Fatal(err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes = %d, conflicts = %d", successes, conflicts)
	}
	var name, email, passwordHash, role, state string
	if err := database.QueryRowContext(t.Context(), `SELECT org.name, acc.normalized_email, acc.password_hash, member.role, member.state FROM memberships member JOIN organizations org ON org.id = member.org_id JOIN accounts acc ON acc.id = member.account_id`).Scan(&name, &email, &passwordHash, &role, &state); err != nil {
		t.Fatal(err)
	}
	if name != "MIDR" || email != "owner@example.test" || role != "owner" || state != "active" || !domain.VerifyPassword(passwordHash, password) {
		t.Fatal("bootstrap did not create the expected organization, account and owner with a valid password hash")
	}
	var organizationCount, accountCount, membershipCount int
	if err := database.QueryRowContext(t.Context(), `SELECT (SELECT count(*) FROM organizations), (SELECT count(*) FROM accounts), (SELECT count(*) FROM memberships)`).Scan(&organizationCount, &accountCount, &membershipCount); err != nil {
		t.Fatal(err)
	}
	if organizationCount != 1 || accountCount != 1 || membershipCount != 1 {
		t.Fatalf("bootstrap created extra rows: %d organizations, %d accounts, %d memberships", organizationCount, accountCount, membershipCount)
	}
}

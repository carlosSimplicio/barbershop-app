package auth

import (
	"testing"

	"github.com/google/uuid"
)

func TestStaffScopeLimitsProfessionalsToTheirOwnRecords(t *testing.T) {
	tenant, professional, colleague := uuid.New(), uuid.New(), uuid.New()
	owner := Principal{UserID: uuid.NewString(), EstablishmentID: tenant.String(), Role: "owner"}
	staff := Principal{UserID: professional.String(), EstablishmentID: tenant.String(), Role: "professional"}
	only := func(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }
	pending := staff
	pending.PasswordChangeRequired = true
	client := staff
	client.Role = "client"
	withoutTenant := owner
	withoutTenant.EstablishmentID = ""
	for _, test := range []struct {
		name      string
		principal Principal
		requested uuid.NullUUID
		want      uuid.NullUUID
		ok        bool
	}{
		{"owner reaches the whole establishment", owner, uuid.NullUUID{}, uuid.NullUUID{}, true},
		{"owner names one professional", owner, only(colleague), only(colleague), true},
		{"professional defaults to themselves", staff, uuid.NullUUID{}, only(professional), true},
		{"professional may name themselves", staff, only(professional), only(professional), true},
		{"professional cannot reach a colleague", staff, only(colleague), uuid.NullUUID{}, false},
		{"pending password change", pending, uuid.NullUUID{}, uuid.NullUUID{}, false},
		{"other role", client, uuid.NullUUID{}, uuid.NullUUID{}, false},
		{"principal without establishment", withoutTenant, uuid.NullUUID{}, uuid.NullUUID{}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			gotTenant, gotProfessional, ok := StaffScope(test.principal, test.requested)
			if ok != test.ok || gotProfessional != test.want || ok && gotTenant != tenant {
				t.Fatalf("StaffScope = (%s, %+v, %t), want (%s, %+v, %t)", gotTenant, gotProfessional, ok, tenant, test.want, test.ok)
			}
		})
	}
}

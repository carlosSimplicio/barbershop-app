package auth

import "github.com/google/uuid"

// StaffScope resolves the establishment and the professional that a staff operation applies to.
// The owner reaches the whole establishment or the requested professional, while a professional only
// reaches their own records. Principals pending a password change or with other roles are refused.
// Each slice maps the refusal to its own error.
func StaffScope(principal Principal, requestedProfessional uuid.NullUUID) (uuid.UUID, uuid.NullUUID, bool) {
	tenant, err := uuid.Parse(principal.EstablishmentID)
	if err != nil || principal.PasswordChangeRequired {
		return uuid.Nil, uuid.NullUUID{}, false
	}
	switch principal.Role {
	case "owner":
		return tenant, requestedProfessional, true
	case "professional":
		professional, err := uuid.Parse(principal.UserID)
		if err != nil || requestedProfessional.Valid && requestedProfessional.UUID != professional {
			return uuid.Nil, uuid.NullUUID{}, false
		}
		return tenant, uuid.NullUUID{UUID: professional, Valid: true}, true
	default:
		return uuid.Nil, uuid.NullUUID{}, false
	}
}

package service

import (
	"testing"
	"time"

	"bakeorder/app/model"
)

func TestValidateRegisterRules(t *testing.T) {
	tests := []struct {
		name    string
		req     model.RegisterRequest
		wantErr error
	}{
		{
			name: "valid customer registration",
			req: model.RegisterRequest{
				Name:     "Alisya Safwa",
				Username: "Alisya.01",
				Email:    "alisya@example.com",
				Phone:    "+62 812-3456-7890",
				Password: "Password123",
			},
			wantErr: nil,
		},
		{
			name: "rejects spaces in username",
			req: model.RegisterRequest{
				Name:     "Alisya Safwa",
				Username: "alisya safwa",
				Email:    "alisya@example.com",
				Phone:    "081234567890",
				Password: "Password123",
			},
			wantErr: ErrInvalidUsername,
		},
		{
			name: "rejects short phone",
			req: model.RegisterRequest{
				Name:     "Alisya Safwa",
				Username: "alisya",
				Email:    "alisya@example.com",
				Phone:    "08123",
				Password: "Password123",
			},
			wantErr: ErrInvalidPhone,
		},
		{
			name: "rejects blank password",
			req: model.RegisterRequest{
				Name:     "Alisya Safwa",
				Username: "alisya",
				Email:    "alisya@example.com",
				Phone:    "081234567890",
				Password: "        ",
			},
			wantErr: ErrWeakPassword,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateRegisterRules(tc.req)
			if err != tc.wantErr {
				t.Fatalf("ValidateRegisterRules() err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestIsRefreshTokenUsable(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	revoked := now.Add(-1 * time.Minute)

	if !IsRefreshTokenUsable(model.RefreshToken{ExpiresAt: now.Add(time.Hour)}, now) {
		t.Fatal("expected active non-expired token to be usable")
	}
	if IsRefreshTokenUsable(model.RefreshToken{ExpiresAt: now.Add(time.Hour), RevokedAt: &revoked}, now) {
		t.Fatal("expected revoked token to be unusable")
	}
	if IsRefreshTokenUsable(model.RefreshToken{ExpiresAt: now.Add(-time.Second)}, now) {
		t.Fatal("expected expired token to be unusable")
	}
}

func TestPermissionSetFailClosed(t *testing.T) {
	var nilSet *PermissionSet
	if nilSet.Can(model.RoleAdmin, "order:list") {
		t.Fatal("nil PermissionSet must fail closed")
	}

	perms := NewPermissionSet(map[string][]string{
		model.RoleAdmin:    {"order:list", "role:assign"},
		model.RoleStaff:    {"order:list", "order:confirm:payment"},
		model.RoleCustomer: {"order:create", "order:read:own"},
	})

	if !perms.Can(model.RoleStaff, "order:confirm:payment") {
		t.Fatal("staff should be able to confirm payment")
	}
	if perms.Can(model.RoleCustomer, "order:list") {
		t.Fatal("customer must not be allowed to list all orders")
	}
	if perms.Can("unknown", "order:create") || perms.Can(model.RoleAdmin, "order:lis") {
		t.Fatal("unknown role or misspelled permission must fail closed")
	}
	if !perms.IsKnownRole(model.RoleCustomer) || perms.IsKnownRole("auditor") {
		t.Fatal("IsKnownRole mismatch")
	}
}

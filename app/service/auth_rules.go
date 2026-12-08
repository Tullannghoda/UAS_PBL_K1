package service

import (
	"errors"
	"strings"
	"time"
	"unicode"

	"bakeorder/app/model"
)

var (
	ErrInvalidUsername = errors.New("username hanya boleh huruf, angka, titik, underscore, atau strip (3-50 karakter)")
	ErrInvalidPhone    = errors.New("nomor telepon harus berisi 8 sampai 15 digit")
	ErrWeakPassword    = errors.New("password minimal 8 karakter dan maksimal 72 byte")
)

// NormalizeUsername merapikan username dengan menghapus spasi pinggir dan mengubah ke huruf kecil.
func NormalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// NormalizeEmail merapikan email menjadi huruf kecil tanpa spasi pinggir.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// NormalizePhone merapikan spasi berlebih pada nomor telepon pemesan/pelanggan.
func NormalizePhone(phone string) string {
	return strings.TrimSpace(phone)
}

// ValidateRegisterRules memvalidasi aturan domain tambahan di luar tag struct DTO.
func ValidateRegisterRules(req model.RegisterRequest) error {
	username := NormalizeUsername(req.Username)
	if len(username) < 3 || len(username) > 50 || !isValidUsername(username) {
		return ErrInvalidUsername
	}

	digitCount := countPhoneDigits(req.Phone)
	if digitCount < 8 || digitCount > 15 {
		return ErrInvalidPhone
	}

	if len(strings.TrimSpace(req.Password)) < 8 || len(req.Password) > 72 {
		return ErrWeakPassword
	}

	return nil
}

func isValidUsername(username string) bool {
	for _, r := range username {
		if unicode.IsLower(r) || unicode.IsDigit(r) || r == '.' || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func countPhoneDigits(phone string) int {
	trimmed := strings.TrimSpace(phone)
	if trimmed == "" {
		return 0
	}

	digits := 0
	for i, r := range trimmed {
		switch {
		case unicode.IsDigit(r):
			digits++
		case r == '+' && i == 0:
		case r == ' ' || r == '-':
		default:
			return 0
		}
	}
	return digits
}

// IsRefreshTokenUsable memeriksa apakah refresh token belum dicabut dan belum kedaluwarsa.
func IsRefreshTokenUsable(tok model.RefreshToken, now time.Time) bool {
	if tok.RevokedAt != nil {
		return false
	}
	return tok.ExpiresAt.After(now)
}

// PermissionSet menyimpan pemetaan role -> kumpulan permission di memori secara fail-closed.
type PermissionSet struct {
	byRole map[string]map[string]struct{}
}

// NewPermissionSet membangun PermissionSet dari daftar permission tiap role.
func NewPermissionSet(grants map[string][]string) *PermissionSet {
	byRole := make(map[string]map[string]struct{}, len(grants))
	for role, perms := range grants {
		set := make(map[string]struct{}, len(perms))
		for _, p := range perms {
			set[p] = struct{}{}
		}
		byRole[role] = set
	}
	return &PermissionSet{byRole: byRole}
}

// Can mengembalikan true hanya jika role dikenal dan memiliki permission terkait (fail-closed).
func (p *PermissionSet) Can(role, permission string) bool {
	if p == nil || role == "" || permission == "" {
		return false
	}
	perms, ok := p.byRole[role]
	if !ok {
		return false
	}
	_, allowed := perms[permission]
	return allowed
}

// IsKnownRole memvalidasi apakah role terdaftar dalam sistem RBAC.
func (p *PermissionSet) IsKnownRole(role string) bool {
	if p == nil || role == "" {
		return false
	}
	_, ok := p.byRole[role]
	return ok
}

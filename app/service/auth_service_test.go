package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bakeorder/app/model"
	"bakeorder/app/repository"
	"bakeorder/helper"

	"github.com/gofiber/fiber/v2"
)

type memUserRepo struct {
	nextID int64
	byID   map[int64]model.User
}

func newMemUserRepo() *memUserRepo {
	return &memUserRepo{nextID: 1, byID: make(map[int64]model.User)}
}

func (m *memUserRepo) Create(_ context.Context, u model.User) (model.User, error) {
	for _, existing := range m.byID {
		if strings.EqualFold(existing.Username, u.Username) || strings.EqualFold(existing.Email, u.Email) {
			return model.User{}, repository.ErrUserDuplicate
		}
	}
	u.ID = m.nextID
	m.nextID++
	u.CreatedAt = time.Now()
	m.byID[u.ID] = u
	return u, nil
}

func (m *memUserRepo) FindByUsername(_ context.Context, username string) (model.User, error) {
	for _, u := range m.byID {
		if strings.EqualFold(u.Username, username) {
			return u, nil
		}
	}
	return model.User{}, repository.ErrUserNotFound
}

func (m *memUserRepo) FindByID(_ context.Context, id int64) (model.User, error) {
	u, ok := m.byID[id]
	if !ok {
		return model.User{}, repository.ErrUserNotFound
	}
	return u, nil
}

type memTokenRepo struct {
	byHash map[string]model.RefreshToken
}

func newMemTokenRepo() *memTokenRepo {
	return &memTokenRepo{byHash: make(map[string]model.RefreshToken)}
}

func (m *memTokenRepo) Create(_ context.Context, tok model.RefreshToken) (model.RefreshToken, error) {
	tok.ID = int64(len(m.byHash) + 1)
	tok.CreatedAt = time.Now()
	m.byHash[tok.TokenHash] = tok
	return tok, nil
}

func (m *memTokenRepo) FindByHash(_ context.Context, hash string) (model.RefreshToken, error) {
	tok, ok := m.byHash[hash]
	if !ok {
		return model.RefreshToken{}, repository.ErrRefreshTokenNotFound
	}
	return tok, nil
}

func (m *memTokenRepo) RevokeByHash(_ context.Context, hash string) (bool, error) {
	tok, ok := m.byHash[hash]
	if !ok || tok.RevokedAt != nil {
		return false, nil
	}
	now := time.Now()
	tok.RevokedAt = &now
	m.byHash[hash] = tok
	return true, nil
}

func (m *memTokenRepo) RevokeAllByUser(_ context.Context, userID int64) error {
	now := time.Now()
	for h, tok := range m.byHash {
		if tok.UserID == userID && tok.RevokedAt == nil {
			tok.RevokedAt = &now
			m.byHash[h] = tok
		}
	}
	return nil
}

func newAuthTestApp() *fiber.App {
	users := newMemUserRepo()
	tokens := newMemTokenRepo()
	jwtMgr, _ := helper.NewJWTManager("test-secret-key", 15*time.Minute)
	svc := NewAuthService(users, tokens, jwtMgr, 24*time.Hour)

	app := fiber.New(fiber.Config{
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			if appErr, ok := helper.AsAppError(err); ok {
				return c.Status(appErr.Status).JSON(model.ErrorResponse{
					Success: false,
					Code:    appErr.Code,
					Message: appErr.Message,
					Details: appErr.Details,
				})
			}
			return c.SendStatus(http.StatusInternalServerError)
		},
	})
	app.Post("/register", svc.Register)
	app.Post("/login", svc.Login)
	app.Post("/refresh", svc.Refresh)
	return app
}

func postJSON(app *fiber.App, path string, payload any) (*http.Response, error) {
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return app.Test(req, -1)
}

func TestAuthRegisterLoginRefreshFlow(t *testing.T) {
	app := newAuthTestApp()

	// 1. Register customer baru.
	resp, err := postJSON(app, "/register", map[string]string{
		"name":     "Alisya Safwa",
		"username": "Alisya",
		"email":    "ALISYA@example.com",
		"phone":    "081234567890",
		"password": "Password123",
	})
	if err != nil {
		t.Fatalf("register request failed: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register status = %d, want 201", resp.StatusCode)
	}
	if resp.Header.Get("Location") == "" {
		t.Fatal("expected Location header on 201 Created")
	}

	// 2. Duplikat username/email ditolak 409.
	dupResp, _ := postJSON(app, "/register", map[string]string{
		"name":     "Alisya Lain",
		"username": "alisya",
		"email":    "other@example.com",
		"phone":    "081234567899",
		"password": "Password123",
	})
	if dupResp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate register status = %d, want 409", dupResp.StatusCode)
	}

	// 3. Login password salah ditolak 401.
	badLogin, _ := postJSON(app, "/login", map[string]string{
		"username": "alisya",
		"password": "WrongPassword",
	})
	if badLogin.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad login status = %d, want 401", badLogin.StatusCode)
	}

	// 4. Login valid mengembalikan access & refresh token.
	loginResp, _ := postJSON(app, "/login", map[string]string{
		"username": "Alisya",
		"password": "Password123",
	})
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, want 200", loginResp.StatusCode)
	}
	var loginBody struct {
		Success bool            `json:"success"`
		Data    model.TokenPair `json:"data"`
	}
	if err := json.NewDecoder(loginResp.Body).Decode(&loginBody); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	if loginBody.Data.AccessToken == "" || loginBody.Data.RefreshToken == "" {
		t.Fatal("expected non-empty access and refresh tokens")
	}
	if loginBody.Data.User.Role != model.RoleCustomer {
		t.Fatalf("expected customer role, got %q", loginBody.Data.User.Role)
	}

	// 5. Refresh token rotation berhasil sekali, lalu token lama ditolak jika dipakai ulang.
	refResp, _ := postJSON(app, "/refresh", map[string]string{
		"refresh_token": loginBody.Data.RefreshToken,
	})
	if refResp.StatusCode != http.StatusOK {
		t.Fatalf("refresh status = %d, want 200", refResp.StatusCode)
	}
	reuseResp, _ := postJSON(app, "/refresh", map[string]string{
		"refresh_token": loginBody.Data.RefreshToken,
	})
	if reuseResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("reused refresh token status = %d, want 401", reuseResp.StatusCode)
	}
}

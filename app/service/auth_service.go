package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"bakeorder/app/model"
	"bakeorder/app/repository"
	"bakeorder/helper"

	"github.com/gofiber/fiber/v2"
)

type AuthService struct {
	users      repository.UserRepository
	tokens     repository.RefreshTokenRepository
	jwt        *helper.JWTManager
	refreshTTL time.Duration
	now        func() time.Time
}

func NewAuthService(
	users repository.UserRepository,
	tokens repository.RefreshTokenRepository,
	jwtMgr *helper.JWTManager,
	refreshTTL time.Duration,
) *AuthService {
	return &AuthService{
		users:      users,
		tokens:     tokens,
		jwt:        jwtMgr,
		refreshTTL: refreshTTL,
		now:        time.Now,
	}
}

// Register godoc
// @Summary      Registrasi pelanggan
// @Description  Membuat akun baru dengan role customer.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        body  body      model.RegisterRequest  true  "Data registrasi"
// @Success      201   {object}  model.WebResponse{data=model.UserResponse}
// @Failure      409   {object}  model.ErrorResponse
// @Failure      422   {object}  model.ErrorResponse
// @Router       /auth/register [post]
func (s *AuthService) Register(c *fiber.Ctx) error {
	var req model.RegisterRequest
	if err := helper.ParseBody(c, &req); err != nil {
		return err
	}

	if err := ValidateRegisterRules(req); err != nil {
		return mapRegisterRuleError(err)
	}

	passwordHash, err := helper.HashPassword(req.Password)
	if err != nil {
		return helper.Internal(err)
	}

	// Role selalu dipaksa customer saat registrasi publik untuk mencegah privilege escalation.
	created, err := s.users.Create(c.UserContext(), model.User{
		Name:         strings.TrimSpace(req.Name),
		Username:     NormalizeUsername(req.Username),
		Email:        NormalizeEmail(req.Email),
		PasswordHash: passwordHash,
		Phone:        NormalizePhone(req.Phone),
		Role:         model.RoleCustomer,
		IsActive:     true,
	})
	if err != nil {
		if errors.Is(err, repository.ErrUserDuplicate) {
			return helper.Conflict("username atau email sudah terdaftar")
		}
		return helper.Internal(err)
	}

	location := "/api/v1/users/" + strconv.FormatInt(created.ID, 10)
	return helper.Created(c, location, created.ToUserResponse())
}

// Login godoc
// @Summary      Login
// @Description  Mengembalikan access token dan refresh token. Dibatasi 10 percobaan per menit per IP.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        body  body      model.LoginRequest  true  "Kredensial"
// @Success      200   {object}  model.WebResponse{data=model.TokenPair}
// @Failure      401   {object}  model.ErrorResponse
// @Failure      422   {object}  model.ErrorResponse
// @Failure      429   {object}  model.ErrorResponse
// @Router       /auth/login [post]
func (s *AuthService) Login(c *fiber.Ctx) error {
	var req model.LoginRequest
	if err := helper.ParseBody(c, &req); err != nil {
		return err
	}

	user, err := s.users.FindByUsername(c.UserContext(), NormalizeUsername(req.Username))
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			return helper.Unauthorized("username atau password salah")
		}
		return helper.Internal(err)
	}

	if !user.IsActive || !helper.VerifyPassword(user.PasswordHash, req.Password) {
		return helper.Unauthorized("username atau password salah")
	}

	pair, err := s.issueTokenPair(c.UserContext(), user)
	if err != nil {
		return helper.Internal(err)
	}

	return helper.Success(c, pair, "login berhasil")
}

// Refresh godoc
// @Summary      Perbarui token
// @Description  Menukar refresh token dengan pasangan token baru (rotasi).
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        body  body      model.RefreshRequest  true  "Refresh token"
// @Success      200   {object}  model.WebResponse{data=model.TokenPair}
// @Failure      401   {object}  model.ErrorResponse
// @Failure      422   {object}  model.ErrorResponse
// @Router       /auth/refresh [post]
func (s *AuthService) Refresh(c *fiber.Ctx) error {
	var req model.RefreshRequest
	if err := helper.ParseBody(c, &req); err != nil {
		return err
	}

	hash := helper.HashToken(req.RefreshToken)
	stored, err := s.tokens.FindByHash(c.UserContext(), hash)
	if err != nil {
		if errors.Is(err, repository.ErrRefreshTokenNotFound) {
			return helper.Unauthorized("refresh token tidak valid")
		}
		return helper.Internal(err)
	}

	// Jika token yang sudah dicabut dipakai lagi, cabut semua token aktif milik user terkait.
	if stored.RevokedAt != nil {
		_ = s.tokens.RevokeAllByUser(c.UserContext(), stored.UserID)
		return helper.Unauthorized("refresh token tidak valid atau sudah dicabut")
	}

	if !IsRefreshTokenUsable(stored, s.now()) {
		return helper.Unauthorized("refresh token sudah kedaluwarsa")
	}

	revoked, err := s.tokens.RevokeByHash(c.UserContext(), hash)
	if err != nil {
		return helper.Internal(err)
	}
	if !revoked {
		return helper.Unauthorized("refresh token sudah digunakan")
	}

	user, err := s.users.FindByID(c.UserContext(), stored.UserID)
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			return helper.Unauthorized("akun tidak ditemukan")
		}
		return helper.Internal(err)
	}
	if !user.IsActive {
		return helper.Unauthorized("akun tidak aktif")
	}

	pair, err := s.issueTokenPair(c.UserContext(), user)
	if err != nil {
		return helper.Internal(err)
	}

	return helper.Success(c, pair, "token berhasil diperbarui")
}

func (s *AuthService) issueTokenPair(ctx context.Context, user model.User) (model.TokenPair, error) {
	accessToken, err := s.jwt.GenerateAccessToken(model.AuthUser{
		UserID:   user.ID,
		Username: user.Username,
		Role:     user.Role,
	})
	if err != nil {
		return model.TokenPair{}, err
	}

	plainRefresh, hashRefresh, err := helper.GenerateRefreshToken()
	if err != nil {
		return model.TokenPair{}, err
	}

	_, err = s.tokens.Create(ctx, model.RefreshToken{
		UserID:    user.ID,
		TokenHash: hashRefresh,
		ExpiresAt: s.now().Add(s.refreshTTL),
	})
	if err != nil {
		return model.TokenPair{}, err
	}

	return model.TokenPair{
		AccessToken:  accessToken,
		RefreshToken: plainRefresh,
		TokenType:    "Bearer",
		ExpiresIn:    s.jwt.AccessTTLSeconds(),
		User:         user.ToUserResponse(),
	}, nil
}

func mapRegisterRuleError(err error) error {
	switch {
	case errors.Is(err, ErrInvalidUsername):
		return helper.Validation(map[string]string{"username": err.Error()})
	case errors.Is(err, ErrInvalidPhone):
		return helper.Validation(map[string]string{"phone": err.Error()})
	case errors.Is(err, ErrWeakPassword):
		return helper.Validation(map[string]string{"password": err.Error()})
	default:
		return helper.BadRequest(err.Error())
	}
}

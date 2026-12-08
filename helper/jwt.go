package helper

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"bakeorder/app/model"

	"github.com/golang-jwt/jwt/v5"
)

var (
	ErrInvalidToken = errors.New("token tidak valid")
	ErrExpiredToken = errors.New("token sudah kedaluwarsa")
)

type AccessClaims struct {
	UserID   int64  `json:"uid"`
	Username string `json:"username"`
	Role     string `json:"role"`
	jwt.RegisteredClaims
}

type JWTManager struct {
	secret    []byte
	accessTTL time.Duration
	issuer    string
}

// NewJWTManager membangun manajer JWT dan menolak secret kosong maupun TTL non-positif.
func NewJWTManager(secret string, accessTTL time.Duration) (*JWTManager, error) {
	trimmed := strings.TrimSpace(secret)
	if trimmed == "" {
		return nil, errors.New("JWT_SECRET wajib diisi")
	}
	if accessTTL <= 0 {
		return nil, errors.New("JWT access TTL harus lebih besar dari 0")
	}
	return &JWTManager{
		secret:    []byte(trimmed),
		accessTTL: accessTTL,
		issuer:    "bakeorder-api",
	}, nil
}

// AccessTTLSeconds mengembalikan masa berlaku access token dalam satuan detik.
func (m *JWTManager) AccessTTLSeconds() int64 {
	return int64(m.accessTTL.Seconds())
}

// GenerateAccessToken menerbitkan JWT HS256 untuk identitas user terautentikasi.
func (m *JWTManager) GenerateAccessToken(user model.AuthUser) (string, error) {
	now := time.Now()
	claims := AccessClaims{
		UserID:   user.UserID,
		Username: user.Username,
		Role:     user.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    m.issuer,
			Subject:   fmt.Sprintf("%d", user.UserID),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(m.accessTTL)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", fmt.Errorf("menandatangani token: %w", err)
	}
	return signed, nil
}

// ParseAccessToken memvalidasi tanda tangan HMAC, kedaluwarsa, dan klaim token.
func (m *JWTManager) ParseAccessToken(tokenString string) (model.AuthUser, error) {
	claims := &AccessClaims{}
	parsed, err := jwt.ParseWithClaims(
		tokenString,
		claims,
		func(token *jwt.Token) (any, error) {
			// Tolak algoritma non-HMAC untuk mencegah serangan algorithm confusion.
			if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, ErrInvalidToken
			}
			return m.secret, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
	)
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return model.AuthUser{}, ErrExpiredToken
		}
		return model.AuthUser{}, ErrInvalidToken
	}
	if !parsed.Valid || claims.UserID <= 0 || claims.Role == "" {
		return model.AuthUser{}, ErrInvalidToken
	}

	return model.AuthUser{
		UserID:   claims.UserID,
		Username: claims.Username,
		Role:     claims.Role,
	}, nil
}

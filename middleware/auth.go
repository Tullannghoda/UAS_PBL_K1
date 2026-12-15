package middleware

import (
	"errors"
	"strings"
	"time"

	"bakeorder/helper"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
)

const localUsernameKey = "username"

// RequireAuth memverifikasi Bearer JWT pada header Authorization dan mengisi Locals user.
func RequireAuth(jwtMgr *helper.JWTManager) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if jwtMgr == nil {
			return helper.Internal(errors.New("jwt manager belum dikonfigurasi"))
		}

		header := strings.TrimSpace(c.Get(fiber.HeaderAuthorization))
		if header == "" {
			return helper.Unauthorized("header Authorization wajib disertakan")
		}

		parts := strings.SplitN(header, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
			return helper.Unauthorized("format token harus Bearer <token>")
		}

		authUser, err := jwtMgr.ParseAccessToken(strings.TrimSpace(parts[1]))
		if err != nil {
			if errors.Is(err, helper.ErrExpiredToken) {
				return helper.Unauthorized("access token sudah kedaluwarsa")
			}
			return helper.Unauthorized("access token tidak valid")
		}

		helper.SetAuthUser(c, authUser.UserID, authUser.Role)
		c.Locals(localUsernameKey, authUser.Username)
		return c.Next()
	}
}

// LoginRateLimiter membatasi percobaan login per IP untuk mencegah brute force.
func LoginRateLimiter(maxAttempts int, window time.Duration) fiber.Handler {
	if maxAttempts <= 0 {
		maxAttempts = 10
	}
	if window <= 0 {
		window = time.Minute
	}

	return limiter.New(limiter.Config{
		Max:        maxAttempts,
		Expiration: window,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return helper.NewError(
				fiber.StatusTooManyRequests,
				"TOO_MANY_REQUESTS",
				"terlalu banyak percobaan login, coba lagi sebentar",
			)
		},
	})
}

package middleware

import (
	"bakeorder/app/service"
	"bakeorder/helper"

	"github.com/gofiber/fiber/v2"
)

// RequirePermission menolak request jika role pemanggil tidak memiliki permission terkait (fail-closed).
func RequirePermission(perms *service.PermissionSet, permission string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		role, ok := helper.GetRole(c)
		if !ok {
			return helper.Unauthorized("autentikasi diperlukan")
		}

		if !perms.Can(role, permission) {
			return helper.Forbidden("anda tidak memiliki izin untuk mengakses fitur ini")
		}

		return c.Next()
	}
}

package helper

import "github.com/gofiber/fiber/v2"

const (
	LocalUserID = "user_id"
	LocalRole   = "role"
)

const requestIDLocalKey = "requestid"

func SetAuthUser(c *fiber.Ctx, userID int64, role string) {
	c.Locals(LocalUserID, userID)
	c.Locals(LocalRole, role)
}

func GetUserID(c *fiber.Ctx) (int64, bool) {
	switch v := c.Locals(LocalUserID).(type) {
	case int64:
		return v, true
	case int:
		return int64(v), true
	case uint:
		return int64(v), true
	default:
		return 0, false
	}
}

func GetRole(c *fiber.Ctx) (string, bool) {
	role, ok := c.Locals(LocalRole).(string)
	return role, ok && role != ""
}

func GetRequestID(c *fiber.Ctx) string {
	id, _ := c.Locals(requestIDLocalKey).(string)
	return id
}
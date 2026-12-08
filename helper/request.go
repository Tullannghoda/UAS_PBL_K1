package helper

import (
	"strconv"

	"github.com/gofiber/fiber/v2"
)

func ParseBody(c *fiber.Ctx, dst any) error {
	if err := c.BodyParser(dst); err != nil {
		return BadRequest("format body request tidak valid")
	}
	return Validate(dst)
}

func ParseIDParam(c *fiber.Ctx, name string) (int64, error) {
	id, err := strconv.ParseInt(c.Params(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, BadRequest("parameter " + name + " harus berupa angka positif")
	}
	return id, nil
}

func QueryInt(c *fiber.Ctx, key string, def int) int {
	raw := c.Query(key)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}

func ParseCursorQuery(c *fiber.Ctx) (cursorID int64, limit int, err error) {
	cursorID, err = DecodeCursor(c.Query("cursor"))
	if err != nil {
		return 0, 0, err
	}
	limit = NormalizeLimit(QueryInt(c, "limit", DefaultLimit), DefaultLimit, MaxLimit)
	return cursorID, limit, nil
}
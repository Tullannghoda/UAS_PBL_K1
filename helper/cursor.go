package helper

import (
	"encoding/base64"
	"encoding/json"
)

const (
	DefaultLimit = 20
	MaxLimit     = 100
)

type cursorPayload struct {
	ID int64 `json:"id"`
}

func EncodeCursor(id int64) string {
	raw, _ := json.Marshal(cursorPayload{ID: id})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func DecodeCursor(cursor string) (int64, error) {
	if cursor == "" {
		return 0, nil
	}

	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, BadRequest("cursor tidak valid")
	}

	var p cursorPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.ID < 0 {
		return 0, BadRequest("cursor tidak valid")
	}
	return p.ID, nil
}

func NormalizeLimit(limit, def, max int) int {
	if limit <= 0 {
		return def
	}
	if limit > max {
		return max
	}
	return limit
}
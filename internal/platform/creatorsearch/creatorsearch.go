package creatorsearch

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

var ErrInvalidQuery = errors.New("creator search: invalid query")

type Option struct {
	ActorID     uuid.UUID `json:"actorId"`
	DisplayName string    `json:"displayName"`
}
type Page struct {
	Items      []Option `json:"items"`
	NextCursor string   `json:"nextCursor,omitempty"`
}
type cursorValue struct {
	Query  string `json:"q"`
	Offset int    `json:"o"`
}

func Parse(q, cursor string, limit int) (string, int, int, error) {
	q = strings.TrimSpace(q)
	if utf8.RuneCountInString(q) > 120 || !utf8.ValidString(q) || limit < 0 || limit > 100 || len(cursor) > 1024 {
		return "", 0, 0, ErrInvalidQuery
	}
	if limit == 0 {
		limit = 50
	}
	offset := 0
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			return "", 0, 0, ErrInvalidQuery
		}
		var c cursorValue
		if json.Unmarshal(raw, &c) != nil || c.Query != q || c.Offset < 0 || c.Offset > 2147483547 {
			return "", 0, 0, ErrInvalidQuery
		}
		offset = c.Offset
	}
	return q, offset, limit, nil
}

func Build(items []Option, q string, offset, limit int) Page {
	page := Page{Items: items}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		raw, _ := json.Marshal(cursorValue{Query: q, Offset: offset + limit})
		page.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
	}
	return page
}

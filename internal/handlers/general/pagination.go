package general

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/pilagod/gorm-cursor-paginator/v2/paginator"
)

const (
	DefaultLimitCount = 25
	MaxLimitCount     = 100
)

var DefaultConfig = &paginator.Config{ //nolint:gochecknoglobals //can't turn it into a constant
	Keys:  []string{"CreatedAt", "ID"},
	Limit: DefaultLimitCount,
	Order: paginator.ASC,
}

var (
	errInvalidPageSize    = errors.New("page[size] must be an integer")
	errPageSizeOutOfRange = fmt.Errorf("page[size] must be between 1 and %d", MaxLimitCount)
	errBothCursors        = errors.New("page[after] and page[before] cannot be used together")
	errInvalidCursor      = errors.New("wrong cursor format in page[after] or page[before]")
)

type PaginationLinks struct {
	prev *string
	next *string
}

// NewPaginationLinks builds the prev and next links from the request
// query. A repeated key keeps its first value because ctx.Query, which
// reads every filter and page[size], returns that one. Following a link
// then pages through the same list.
func NewPaginationLinks(ctx *fiber.Ctx, cursor paginator.Cursor) PaginationLinks {
	base := map[string]string{}
	for key, value := range ctx.Request().URI().QueryArgs().All() {
		if _, seen := base[string(key)]; !seen {
			base[string(key)] = string(value)
		}
	}

	delete(base, "page[after]")
	delete(base, "page[before]")

	return PaginationLinks{
		prev: buildLink(base, "page[before]", cursor.Before),
		next: buildLink(base, "page[after]", cursor.After),
	}
}

func buildLink(base map[string]string, key string, cursor *string) *string {
	if cursor == nil {
		return nil
	}

	params := maps.Clone(base)
	params[key] = *cursor

	parts := make([]string, 0, len(params))
	for _, k := range slices.Sorted(maps.Keys(params)) {
		parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(params[k]))
	}

	s := "?" + strings.Join(parts, "&")

	return &s
}

func NewPaginatorWithConfig(ctx *fiber.Ctx, config *paginator.Config) (*paginator.Paginator, error) {
	mergedConf := *DefaultConfig

	if len(config.Keys) != 0 {
		mergedConf.Keys = config.Keys
	}

	if config.Limit != 0 {
		mergedConf.Limit = config.Limit
	}

	if config.Order != "" {
		mergedConf.Order = config.Order
	}

	after, before, err := cursorsFromQuery(ctx)
	if err != nil {
		return nil, err
	}

	paginator := paginator.New(&mergedConf)

	if after != "" {
		paginator.SetAfterCursor(after)
	}

	if before != "" {
		paginator.SetBeforeCursor(before)
	}

	size, err := pageSizeFromQuery(ctx)
	if err != nil {
		return nil, err
	}

	paginator.SetLimit(size)

	return paginator, nil
}

// cursorsFromQuery returns the page[after] and page[before] cursors.
func cursorsFromQuery(ctx *fiber.Ctx) (string, string, error) {
	after := ctx.Query("page[after]")
	before := ctx.Query("page[before]")

	// The paginator applies only one cursor, so a request with both
	// would silently lose page[before].
	if after != "" && before != "" {
		return "", "", errBothCursors
	}

	if cursorHoldsNUL(after) || cursorHoldsNUL(before) {
		return "", "", errInvalidCursor
	}

	return after, before, nil
}

// cursorHoldsNUL reports whether a cursor decodes to a string value
// with a NUL character. The cursor is base64 of a JSON array, so the
// checks on the raw query never see its values, and PostgreSQL refuses
// a NUL in the id condition the paginator builds from it. A cursor that
// doesn't decode is left to the paginator, which refuses it as well.
func cursorHoldsNUL(cursor string) bool {
	if cursor == "" {
		return false
	}

	raw, err := base64.StdEncoding.DecodeString(cursor)
	if err != nil {
		return false
	}

	var values []any
	if json.Unmarshal(raw, &values) != nil {
		return false
	}

	for _, value := range values {
		if s, ok := value.(string); ok && strings.ContainsRune(s, 0) {
			return true
		}
	}

	return false
}

func pageSizeFromQuery(ctx *fiber.Ctx) (int, error) {
	raw := ctx.Query("page[size]")
	if raw == "" {
		return DefaultLimitCount, nil
	}

	size, err := strconv.Atoi(raw)
	if err != nil {
		return 0, errInvalidPageSize
	}

	if size < 1 {
		return 0, errPageSizeOutOfRange
	}

	if size > MaxLimitCount {
		return MaxLimitCount, nil
	}

	return size, nil
}

func (links PaginationLinks) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Prev *string `json:"prev"`
		Next *string `json:"next"`
	}{
		Prev: links.prev,
		Next: links.next,
	})
}

package common

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestApp() *fiber.App {
	return fiber.New(fiber.Config{ErrorHandler: CustomErrorHandler})
}

func TestCustomErrorHandler_FiberError(t *testing.T) {
	app := newTestApp()
	app.Get("/bad-input", func(ctx *fiber.Ctx) error {
		return fiber.NewError(fiber.StatusBadRequest, "bad input")
	})

	req, err := http.NewRequest(http.MethodGet, "/bad-input", nil)
	require.NoError(t, err)
	req.Host = "localhost"

	res, err := app.Test(req, -1)
	require.NoError(t, err)

	assert.Equal(t, fiber.StatusBadRequest, res.StatusCode)

	var body ProblemJSONError
	require.NoError(t, json.NewDecoder(res.Body).Decode(&body))

	assert.Equal(t, http.StatusText(fiber.StatusBadRequest), body.Title)
	assert.Equal(t, "bad input", body.Detail)
	assert.Equal(t, fiber.StatusBadRequest, body.Status)
}

func TestCustomErrorHandler_ProblemJSON(t *testing.T) {
	app := newTestApp()
	app.Get("/problem", func(ctx *fiber.Ctx) error {
		return Error(fiber.StatusUnprocessableEntity, "validation failed", "field x is missing")
	})

	req, err := http.NewRequest(http.MethodGet, "/problem", nil)
	require.NoError(t, err)
	req.Host = "localhost"

	res, err := app.Test(req, -1)
	require.NoError(t, err)

	assert.Equal(t, fiber.StatusUnprocessableEntity, res.StatusCode)

	var body ProblemJSONError
	require.NoError(t, json.NewDecoder(res.Body).Decode(&body))

	assert.Equal(t, "validation failed", body.Title)
}

func TestCustomErrorHandler_AuthError(t *testing.T) {
	app := newTestApp()
	app.Get("/auth", func(ctx *fiber.Ctx) error {
		return ErrAuthentication
	})

	req, err := http.NewRequest(http.MethodGet, "/auth", nil)
	require.NoError(t, err)
	req.Host = "localhost"

	res, err := app.Test(req, -1)
	require.NoError(t, err)

	assert.Equal(t, fiber.StatusUnauthorized, res.StatusCode)
}

// An error nothing classified is a server failure, and its text can
// carry the schema or the failing statement, so it stays in the log.
func TestCustomErrorHandler_UnknownError(t *testing.T) {
	app := newTestApp()
	app.Get("/unknown", func(ctx *fiber.Ctx) error {
		return errors.New(`pq: relation "secret_table" does not exist`)
	})

	req, err := http.NewRequest(http.MethodGet, "/unknown", nil)
	require.NoError(t, err)
	req.Host = "localhost"

	res, err := app.Test(req, -1)
	require.NoError(t, err)

	assert.Equal(t, fiber.StatusInternalServerError, res.StatusCode)

	raw, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "secret_table")

	var body ProblemJSONError
	require.NoError(t, json.Unmarshal(raw, &body))

	assert.Equal(t, fiber.ErrInternalServerError.Message, body.Title)
	assert.Equal(t, fiber.ErrInternalServerError.Message, body.Detail)
	assert.Equal(t, fiber.StatusInternalServerError, body.Status)
}

// The client gets a generic body for every server error, so the log line
// is the only place its cause shows up. Client errors are not logged.
func TestCustomErrorHandler_LogsServerErrors(t *testing.T) {
	cause := errors.New(`pq: relation "secret_table" does not exist`)

	for _, test := range []struct {
		name string
		err  error
		want string
	}{
		{
			name: "problem with a cause",
			err:  InternalServerError("can't get Item", cause),
			want: `500 on GET /fail: can't get Item: pq: relation "secret_table" does not exist` + "\n",
		},
		{
			name: "problem without a cause",
			err:  Error(fiber.StatusServiceUnavailable, "can't search Items", "too busy"),
			want: "503 on GET /fail: can't search Items: too busy\n",
		},
		{
			name: "fiber error",
			err:  fiber.ErrBadGateway,
			want: "502 on GET /fail: Bad Gateway\n",
		},
		{
			name: "unclassified error",
			err:  cause,
			want: `500 on GET /fail: pq: relation "secret_table" does not exist` + "\n",
		},
		{
			name: "client error",
			err:  Error(fiber.StatusNotFound, "can't get Item", "Item was not found"),
		},
		{
			name: "authentication error",
			err:  ErrAuthentication,
		},
	} {
		// Not parallel: each case reads the log it writes.
		t.Run(test.name, func(t *testing.T) {
			var logged bytes.Buffer

			log.SetOutput(&logged)
			log.SetFlags(0)
			t.Cleanup(func() {
				log.SetOutput(os.Stderr)
				log.SetFlags(log.LstdFlags)
			})

			app := newTestApp()
			app.Get("/fail", func(ctx *fiber.Ctx) error {
				return test.err
			})

			req, err := http.NewRequest(http.MethodGet, "/fail", nil)
			require.NoError(t, err)
			req.Host = "localhost"

			res, err := app.Test(req, -1)
			require.NoError(t, err)

			raw, err := io.ReadAll(res.Body)
			require.NoError(t, err)
			assert.NotContains(t, string(raw), "secret_table")

			assert.Equal(t, test.want, logged.String())
		})
	}
}

func TestWithoutQuotes(t *testing.T) {
	t.Parallel()

	for input, want := range map[string]string{
		"buffer size=12":                           "buffer size=12",
		`invalid header value "a\x01b": size=3`:    "invalid header value [3 bytes]: size=3",
		`method "G@T" in "G@T / HTTP/1.1\r\nA: b"`: "method [3 bytes] in [20 bytes]",
		`contents: "GET / HTTP/1.1"..."X: y"`:      "contents: [14 bytes]...[4 bytes]",
		`contents: "Authorization: v2.local`:       "contents: [redacted]",
	} {
		assert.Equal(t, want, withoutQuotes(input), input)
	}
}

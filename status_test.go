package main

import (
	"bytes"
	"context"
	"io"
	"log"
	"os"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/publiccodeyml/open-catalog-api/internal/common"
	"github.com/publiccodeyml/open-catalog-api/internal/database"
	"github.com/publiccodeyml/open-catalog-api/internal/handlers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestHealthEndpoints(t *testing.T) {
	tests := []TestCase{
		{
			query:               "GET /livez",
			expectedCode:        200,
			expectedBody:        "OK",
			expectedContentType: "text/plain; charset=utf-8",
		},
		{
			query:               "GET /readyz",
			expectedCode:        200,
			expectedBody:        "OK",
			expectedContentType: "text/plain; charset=utf-8",
		},
		{
			query:               "GET /v1/status",
			expectedCode:        204,
			expectedBody:        "",
			expectedContentType: "",
		},
	}

	runTestCases(t, tests)
}

func TestStatusCacheHeaders(t *testing.T) {
	loadFixtures(t)

	req, err := newTestRequest("GET", "/v1/status", nil)
	require.NoError(t, err)

	res, err := app.Test(req, -1)
	require.NoError(t, err)

	assert.Equal(t, 204, res.StatusCode)
	assert.Equal(t, "no-cache", res.Header.Get("Cache-Control"))
}

func TestReadinessWhileRequestsHoldEveryConnection(t *testing.T) {
	if dbDriver == "sqlite3" {
		t.Skip("on SQLite the readiness check shares the unbounded request pool")
	}

	pool, err := gormDB.DB()
	require.NoError(t, err)

	for range pool.Stats().MaxOpenConnections {
		conn, err := pool.Conn(context.Background())
		require.NoError(t, err)

		t.Cleanup(func() { require.NoError(t, conn.Close()) })
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	_, err = pool.Conn(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded, "every pool connection should be taken")

	req, err := newTestRequest("GET", "/readyz", nil)
	require.NoError(t, err)

	// The kubelet gives a probe 1 second unless timeoutSeconds says otherwise.
	res, err := app.Test(req, 1000)
	require.NoError(t, err)

	t.Cleanup(func() { require.NoError(t, res.Body.Close()) })

	assert.Equal(t, 200, res.StatusCode)
}

func TestHealthEndpointsWhenDatabaseUnavailable(t *testing.T) {
	unavailableDB, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)

	pool, err := unavailableDB.DB()
	require.NoError(t, err)
	require.NoError(t, pool.Close())

	healthApp := fiber.New(fiber.Config{ErrorHandler: common.CustomErrorHandler})
	readiness, err := database.NewReadinessCheck("file:"+t.Name(), unavailableDB)
	require.NoError(t, err)

	healthApp.Use(newHealthcheck(readiness))
	healthApp.Get("/v1/status", handlers.NewStatus(unavailableDB).GetStatus)
	healthApp.Get("/v1/software", handlers.NewSoftware(unavailableDB).GetAllSoftware)
	t.Cleanup(func() { require.NoError(t, healthApp.Shutdown()) })

	tests := []struct {
		path                string
		expectedCode        int
		expectedBody        string
		expectedContentType string
		// expectedLog is the line the API logs, the reason the client
		// is not told.
		expectedLog string
	}{
		{
			path:                "/livez",
			expectedCode:        200,
			expectedBody:        "OK",
			expectedContentType: "text/plain; charset=utf-8",
		},
		{
			path:                "/readyz",
			expectedCode:        503,
			expectedBody:        "Service Unavailable",
			expectedContentType: "text/plain; charset=utf-8",
			expectedLog:         "not ready, the database does not answer: database not ready: sql: database is closed",
		},
		{
			path:                "/v1/status",
			expectedCode:        500,
			expectedBody:        `{"title":"can't connect to database","detail":"Internal Server Error","status":500}`,
			expectedContentType: "application/problem+json",
			expectedLog:         "500 on GET /v1/status: can't connect to database: sql: database is closed",
		},
		{
			path:                "/v1/software",
			expectedCode:        500,
			expectedBody:        `{"title":"can't get Software","detail":"Internal Server Error","status":500}`,
			expectedContentType: "application/problem+json",
			expectedLog:         "500 on GET /v1/software: can't get Software: sql: database is closed",
		},
	}

	for _, test := range tests {
		// Not parallel: each case reads the log it writes.
		t.Run(test.path, func(t *testing.T) {
			var logged bytes.Buffer

			log.SetOutput(&logged)
			t.Cleanup(func() { log.SetOutput(os.Stderr) })

			req, err := newTestRequest("GET", test.path, nil)
			require.NoError(t, err)

			res, err := healthApp.Test(req, -1)
			require.NoError(t, err)

			t.Cleanup(func() { require.NoError(t, res.Body.Close()) })

			assert.Equal(t, test.expectedCode, res.StatusCode)
			body, err := io.ReadAll(res.Body)
			require.NoError(t, err)
			switch test.path {
			case "/v1/status":
				assert.JSONEq(t, test.expectedBody, string(body))
				assert.Equal(t, "no-cache", res.Header.Get("Cache-Control"))
			case "/v1/software":
				assert.JSONEq(t, test.expectedBody, string(body))
			default:
				assert.Equal(t, test.expectedBody, string(body))
			}
			assert.Equal(t, test.expectedContentType, res.Header.Get("Content-Type"))

			if test.expectedLog == "" {
				assert.Empty(t, logged.String())
			} else {
				assert.Contains(t, logged.String(), test.expectedLog+"\n")
			}
		})
	}
}

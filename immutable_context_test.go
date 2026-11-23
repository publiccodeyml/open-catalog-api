package main

import (
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRequestValuesOutliveTheHandler covers values a handler hands to
// work that runs after the response, like the ID a delete webhook
// reports once the debounce delay is over. Later requests on the same
// pooled context must not change them.
func TestRequestValuesOutliveTheHandler(t *testing.T) {
	const (
		deletedID = "c353756e-8597-4e46-a99b-7da2e141603b"
		laterID   = "ffffffff-ffff-ffff-ffff-ffffffffffff"
	)

	var kept string

	testApp := fiber.New(appConfig())
	testApp.Delete("/v1/software/:id", func(ctx *fiber.Ctx) error {
		kept = ctx.Params("id")

		return ctx.SendStatus(fiber.StatusNoContent)
	})
	testApp.Get("/v1/software/:id", func(ctx *fiber.Ctx) error {
		return ctx.SendStatus(fiber.StatusNotFound)
	})

	request, err := newTestRequest(http.MethodDelete, "/v1/software/"+deletedID, nil)
	require.NoError(t, err)
	response, err := testApp.Test(request, -1)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	require.Equal(t, http.StatusNoContent, response.StatusCode)

	for range 20 {
		request, err := newTestRequest(http.MethodGet, "/v1/software/"+laterID, nil)
		require.NoError(t, err)
		response, err := testApp.Test(request, -1)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
	}

	assert.Equal(t, deletedID, kept)
}

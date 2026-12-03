package common

import (
	"errors"
	"fmt"
	"io"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/utils"
)

// LimitRequestBody reads the streamed request body into memory, refusing
// with 413 a body longer than limit bytes. The server streams request
// bodies because fasthttp otherwise allocates the declared Content-Length
// before running any handler, so request headers alone, without a token,
// cost the server the whole limit per connection. Streaming drops the
// server's own body limit, so it is enforced here, before any handler
// reads the body.
//
// GET and HEAD requests are public and no route reads their body, so a
// body on them is refused with 400 before any of it is read.
func LimitRequestBody(limit int) fiber.Handler {
	tooLarge := fmt.Sprintf("request bodies must not be longer than %d bytes", limit)

	return func(ctx *fiber.Ctx) error {
		request := ctx.Request()

		if request.Header.IsGet() || request.Header.IsHead() {
			return refuseBody(ctx)
		}

		if request.Header.ContentLength() > limit {
			return Error(fiber.StatusRequestEntityTooLarge,
				utils.StatusMessage(fiber.StatusRequestEntityTooLarge), tooLarge)
		}

		stream := request.BodyStream()
		if stream == nil {
			return ctx.Next()
		}

		body, err := io.ReadAll(io.LimitReader(stream, int64(limit)+1))
		if err != nil {
			return Error(fiber.StatusBadRequest, utils.StatusMessage(fiber.StatusBadRequest),
				"the request body could not be read")
		}

		if len(body) > limit {
			return Error(fiber.StatusRequestEntityTooLarge,
				utils.StatusMessage(fiber.StatusRequestEntityTooLarge), tooLarge)
		}

		request.SetBodyRaw(body)

		return ctx.Next()
	}
}

// refuseBody lets a request without a body through and refuses one that
// has a body. A chunked body is empty when its stream ends before the
// first byte, which a one byte read tells without buffering the rest.
func refuseBody(ctx *fiber.Ctx) error {
	request := ctx.Request()

	// Body() would read the whole stream, so only the stream is read.
	hasBody := request.Header.ContentLength() > 0
	if stream := request.BodyStream(); !hasBody && stream != nil {
		read, err := stream.Read(make([]byte, 1))
		if err != nil && !errors.Is(err, io.EOF) {
			return Error(fiber.StatusBadRequest, utils.StatusMessage(fiber.StatusBadRequest),
				"the request body could not be read")
		}

		hasBody = read > 0
	}

	if hasBody {
		return Error(fiber.StatusBadRequest, utils.StatusMessage(fiber.StatusBadRequest),
			ctx.Method()+" requests must not have a body")
	}

	return ctx.Next()
}

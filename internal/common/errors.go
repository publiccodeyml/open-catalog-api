package common

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/valyala/fasthttp"
)

var (
	ErrAuthentication  = errors.New("token authentication failed")
	ErrInvalidDateTime = errors.New("invalid date time format (RFC 3339 needed)")
	ErrKeyLen          = errors.New("PASETO_KEY must be 32 bytes long once base64-decoded")
)

// MalformedRequestDetail is the detail of the 400 sent for a request the
// HTTP server could not parse.
const MalformedRequestDetail = "the request could not be parsed"

// requestParseError hides the text of a parse error and keeps the error
// itself, so Fiber still maps oversized headers or bodies to their own
// status.
type requestParseError struct {
	err error
}

func (e requestParseError) Error() string { return MalformedRequestDetail }

func (e requestParseError) Unwrap() error { return e.err }

// HideRequestParseErrors keeps the text of request parse errors out of the
// response and the log. fasthttp quotes the raw request in it, and behind a
// proxy that is the request as the proxy forwarded it, with the headers it
// added.
func HideRequestParseErrors(server *fasthttp.Server) {
	// Most errors stop quoting the request, but not all of them: a request
	// line without a second space still quotes the whole header block.
	server.SecureErrorLogMessage = true

	handle := server.ErrorHandler

	server.ErrorHandler = func(ctx *fasthttp.RequestCtx, err error) {
		// Fiber tells timeouts apart by the text of the error, and answers
		// them with a fixed message.
		if !strings.Contains(err.Error(), "timeout") {
			log.Printf("unparsable request from %s: %s", ctx.RemoteAddr(), withoutQuotes(err.Error()))

			err = requestParseError{err: err}
		}

		handle(ctx, err)
	}
}

// withoutQuotes replaces the quoted strings fasthttp puts in its errors with
// their length, as they hold bytes of the request, credentials included.
func withoutQuotes(text string) string {
	var out strings.Builder

	for {
		start := strings.IndexByte(text, '"')
		if start < 0 {
			break
		}

		quoted, err := strconv.QuotedPrefix(text[start:])
		if err != nil {
			// An unterminated quote: drop everything after it.
			out.WriteString(text[:start])
			out.WriteString("[redacted]")

			return out.String()
		}

		unquoted, _ := strconv.Unquote(quoted)

		out.WriteString(text[:start])
		fmt.Fprintf(&out, "[%d bytes]", len(unquoted))

		text = text[start+len(quoted):]
	}

	out.WriteString(text)

	return out.String()
}

// InternalServerError is the 500 Problem JSON error for a failure of the
// server. The client gets a generic detail, CustomErrorHandler logs cause.
func InternalServerError(title string, cause error) ProblemJSONError {
	problem := Error(fiber.StatusInternalServerError, title, fiber.ErrInternalServerError.Message)
	problem.cause = cause

	return problem
}

func Error(status int, title string, detail string) ProblemJSONError {
	return ProblemJSONError{Title: title, Detail: detail, Status: status}
}

func ErrorWithValidationErrors(
	status int, title string, validationErrors []ValidationError,
) ProblemJSONError {
	detail := GenerateErrorDetails(validationErrors)

	return ProblemJSONError{Title: title, Detail: detail, Status: status, ValidationErrors: validationErrors}
}

func CustomErrorHandler(ctx *fiber.Ctx, err error) error {
	var problemJSON *ProblemJSONError

	if e, ok := errors.AsType[*fiber.Error](err); ok {
		problemJSON = &ProblemJSONError{Status: e.Code, Title: http.StatusText(e.Code), Detail: e.Message}
	}

	if errors.Is(err, ErrAuthentication) {
		problemJSON = &ProblemJSONError{
			Status: fiber.StatusUnauthorized,
			Title:  err.Error(),
			Detail: "a valid PASETO token is required in the Authorization header",
		}
	}

	if problemJSON == nil {
		//nolint:errorlint
		switch typed := err.(type) {
		case ProblemJSONError:
			problemJSON = &typed
		default:
			// Nothing classified this error, so it is a failure of the
			// server, and its text can carry the schema or the failing
			// statement: it goes to the log, the client gets a generic 500.
			problemJSON = &ProblemJSONError{
				Status: fiber.StatusInternalServerError,
				Title:  fiber.ErrInternalServerError.Message,
				Detail: fiber.ErrInternalServerError.Message,
			}
		}
	}

	// The client never sees why the server failed, so the log has to say.
	if problemJSON.Status >= fiber.StatusInternalServerError {
		log.Printf("%d on %s %s: %s", problemJSON.Status, ctx.Method(), ctx.Path(), serverErrorCause(err))
	}

	ctx.Status(problemJSON.Status)

	return ctx.JSON(problemJSON, "application/problem+json")
}

// serverErrorCause is what the log says about a server error: the cause a
// Problem JSON error carries, or its own title and detail when it has none.
func serverErrorCause(err error) string {
	//nolint:errorlint
	problem, ok := err.(ProblemJSONError)
	if !ok {
		return err.Error()
	}

	if problem.cause != nil {
		return problem.Title + ": " + problem.cause.Error()
	}

	return problem.Title + ": " + problem.Detail
}

package common

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"mime"
	"net"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v2"
	"github.com/publiccodeyml/open-catalog-api/internal/jsondecoder"
)

// hostValidator runs the `fqdn` tag against the host of a candidate URL.
// Kept as a separate instance so we don't recurse into the struct-level
// validator we are already running.
//
//nolint:gochecknoglobals // shared validator instance for the host check
var hostValidator = validator.New()

const (
	tagPosition      = 2
	maxProvidedValue = 255
	normalizedMaxTag = "normalized_max"

	// A webhook URL is validated while a request is being served, so the
	// resolution has to give up quickly if the resolver is slow.
	webhookLookupTimeout = 2 * time.Second
)

type ValidationError struct {
	Field string `json:"field"`
	Rule  string `json:"rule"`
	Value string `json:"value"`
}

// IsForbiddenIP reports whether ipAddress must not be dialed by the webhook
// dispatcher. IsPrivate covers RFC 1918 and RFC 4193. RFC 6598 shared
// address space is not publicly routable either.
func IsForbiddenIP(ipAddress net.IP) bool {
	// A NAT64 or 6to4 gateway forwards these addresses to the IPv4 host
	// they carry, so that host has to pass the same checks.
	if embedded := embeddedIPv4(ipAddress); embedded != nil {
		return IsForbiddenIP(embedded)
	}

	ipv4 := ipAddress.To4()

	return ipAddress.IsLoopback() ||
		ipAddress.IsLinkLocalUnicast() ||
		ipAddress.IsLinkLocalMulticast() ||
		ipAddress.IsUnspecified() ||
		ipAddress.IsPrivate() ||
		(ipv4 != nil && ipv4[0] == 100 && ipv4[1]&0xc0 == 0x40)
}

// embeddedIPv4 returns the IPv4 address carried by a NAT64 address in the
// RFC 6052 well-known prefix 64:ff9b::/96 or by a RFC 3056 6to4 address in
// 2002::/16, or nil for any other address.
func embeddedIPv4(ipAddress net.IP) net.IP {
	ipv6 := ipAddress.To16()
	if ipv6 == nil || ipAddress.To4() != nil {
		return nil
	}

	nat64Prefix := []byte{0, 0x64, 0xff, 0x9b, 0, 0, 0, 0, 0, 0, 0, 0}
	if bytes.Equal(ipv6[:len(nat64Prefix)], nat64Prefix) {
		return net.IPv4(ipv6[12], ipv6[13], ipv6[14], ipv6[15])
	}

	if ipv6[0] == 0x20 && ipv6[1] == 0x02 {
		return net.IPv4(ipv6[2], ipv6[3], ipv6[4], ipv6[5])
	}

	return nil
}

// validateGitHubWebhook requires a github format webhook to target the
// repository_dispatch endpoint, the one URL its payload is valid for.
// Anything else would receive the bearer secret for nothing.
func validateGitHubWebhook(level validator.StructLevel) {
	webhook, ok := reflect.TypeAssert[Webhook](level.Current())
	if !ok || webhook.Format != WebhookFormatGitHub {
		return
	}

	parsed, err := url.Parse(webhook.URL)
	if err != nil {
		level.ReportError(webhook.URL, "url", "URL", "github_api_url", "")

		return
	}

	parts := strings.Split(parsed.Path, "/")
	dispatchPath := len(parts) == 5 &&
		parts[1] == "repos" && parts[2] != "" && parts[3] != "" &&
		parts[4] == "dispatches"

	if parsed.Hostname() != "api.github.com" || !dispatchPath {
		level.ReportError(webhook.URL, "url", "URL", "github_api_url", "")
	}
}

// validateWebhookURL rejects URLs that are not HTTPS, contain userinfo, or
// resolve to a private/loopback/link-local address.
func validateWebhookURL(fl validator.FieldLevel) bool {
	parsed, err := url.Parse(fl.Field().String())
	if err != nil {
		return false
	}

	if parsed.Scheme != "https" {
		return false
	}

	if parsed.User != nil {
		return false
	}

	host := parsed.Hostname()
	if host == "" {
		return false
	}

	if ip := net.ParseIP(host); ip != nil {
		return !IsForbiddenIP(ip)
	}

	ctx, cancel := context.WithTimeout(context.Background(), webhookLookupTimeout)
	defer cancel()

	// Resolution is best effort at registration time, so a name that does not
	// resolve yet is accepted. The dispatcher checks again before every send.
	addrs, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil {
		return true
	}

	for _, addr := range addrs {
		if ip := net.ParseIP(addr); ip != nil && IsForbiddenIP(ip) {
			return false
		}
	}

	return true
}

// requestValidator is built once: a Validate instance caches the parsed
// tags of every struct it sees and is safe for concurrent use, so a new
// one per request parsed the same tags again on every call.
//
//nolint:gochecknoglobals // one shared instance is the point
var requestValidator = sync.OnceValue(newRequestValidator)

func newRequestValidator() *validator.Validate {
	validate := validator.New()
	// https://github.com/go-playground/validator/issues/258#issuecomment-257281334
	validate.RegisterTagNameFunc(func(fld reflect.StructField) string {
		return strings.SplitN(fld.Tag.Get("json"), ",", tagPosition)[0]
	})

	_ = validate.RegisterValidationCtx("url", urlWithoutSpaces("url"))
	_ = validate.RegisterValidationCtx("http_url", urlWithoutSpaces("http_url"))
	_ = validate.RegisterValidation("code_hosting_url", validateCodeHostingURL)
	_ = validate.RegisterValidation(normalizedMaxTag, validateNormalizedMax)
	_ = validate.RegisterValidation("webhook_url", validateWebhookURL)
	validate.RegisterStructValidation(validateGitHubWebhook, Webhook{})

	return validate
}

func ValidateStruct(validateStruct any) []ValidationError {
	return validateStructCtx(context.Background(), validateStruct)
}

// ValidatePatchedStruct is ValidateStruct for an entity a PATCH produced.
// The URLs in stored are the ones the entity held before the patch: they
// are not refused for a percent encoded invisible character.
func ValidatePatchedStruct(validateStruct any, stored []string) []ValidationError {
	return validateStructCtx(context.WithValue(context.Background(), storedURLsKey{}, stored), validateStruct)
}

func validateStructCtx(ctx context.Context, validateStruct any) []ValidationError {
	var validationErrors []ValidationError

	if err := requestValidator().StructCtx(ctx, validateStruct); err != nil {
		ve, ok := errors.AsType[validator.ValidationErrors](err)
		if !ok {
			return nil
		}

		for _, err := range ve {
			var value string

			value, ok := err.Value().(string)

			if !ok {
				value = ""
			}

			valueRunes := []rune(value)
			if len(valueRunes) > maxProvidedValue {
				value = string(valueRunes[:maxProvidedValue])
			}

			rule := err.Tag()
			// Clients see the same rule as for any other value over its
			// limit.
			if rule == normalizedMaxTag {
				rule = "max"
			}

			validationErrors = append(validationErrors, ValidationError{
				Field: err.Field(),
				Rule:  rule,
				Value: value,
			})
		}
	}

	return validationErrors
}

// CheckJSONContentType answers 415 when the request has no Content-Type or
// names one that is not JSON. BodyParser would otherwise decode XML and form
// bodies, which skip the unknown field check and are not part of the API,
// and refuse a body without a Content-Type as malformed JSON.
func CheckJSONContentType(ctx *fiber.Ctx, errorMessage string) error {
	contentType := ctx.Get(fiber.HeaderContentType)

	mediaType, _, err := mime.ParseMediaType(contentType)
	if err == nil && (mediaType == fiber.MIMEApplicationJSON ||
		strings.HasPrefix(mediaType, "application/") && strings.HasSuffix(mediaType, "+json")) {
		return nil
	}

	return Error(fiber.StatusUnsupportedMediaType, errorMessage, "Content-Type must be a JSON media type")
}

func ValidateRequestEntity(ctx *fiber.Ctx, request any, errorMessage string) error {
	if err := CheckJSONContentType(ctx, errorMessage); err != nil {
		return err
	}

	if err := CheckNULCharacters(ctx.Body(), errorMessage); err != nil {
		return err
	}

	if err := ctx.BodyParser(request); err != nil {
		if errors.Is(err, jsondecoder.ErrUnknownField) {
			return Error(fiber.StatusUnprocessableEntity, errorMessage, err.Error())
		}

		// The detail names the field by its pointer and leaves out the
		// decoder text, which describes Go types.
		if semErr, ok := errors.AsType[*json.SemanticError](err); ok && semErr.JSONPointer != "" {
			return Error(fiber.StatusBadRequest, errorMessage, "wrong type for "+string(semErr.JSONPointer))
		}

		return Error(fiber.StatusBadRequest, errorMessage, "invalid or malformed JSON")
	}

	if err := ValidateStruct(request); err != nil {
		return ErrorWithValidationErrors(
			fiber.StatusUnprocessableEntity, errorMessage, err,
		)
	}

	return nil
}

// urlWithoutSpaces runs the validator's own URL rule and also refuses
// whitespace and invisible characters. The rule accepts a trailing or inner
// space, a zero width space or a soft hyphen that normalization then stores
// percent encoded, a URL that matches no other row and no real page. The
// same characters percent encoded are refused too, except %20: a project
// name with spaces is part of real repository URLs, such as on Azure DevOps.
func urlWithoutSpaces(tag string) validator.FuncCtx {
	return func(ctx context.Context, fl validator.FieldLevel) bool {
		value := fl.Field().String()
		if hasInvisibleRune(value) {
			return false
		}

		if hasInvalidEncodedCharacters(value) && !isStoredURL(ctx, value) {
			return false
		}

		return hostValidator.Var(value, tag) == nil
	}
}

// hasInvisibleRune reports whitespace, control and format (Cf) characters
// such as U+200B, U+00AD, U+FEFF or U+200E.
func hasInvisibleRune(value string) bool {
	return strings.ContainsFunc(value, isInvisibleRune)
}

// hasInvalidEncodedCharacters reports malformed percent escapes or an invisible
// character other than a plain space in the percent decoded value.
func hasInvalidEncodedCharacters(value string) bool {
	decoded, err := url.PathUnescape(value)
	if err != nil {
		return true
	}

	return strings.ContainsFunc(decoded, func(r rune) bool {
		return r != ' ' && isInvisibleRune(r)
	})
}

func isInvisibleRune(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
}

type storedURLsKey struct{}

// isStoredURL reports a URL the entity already held before the PATCH being
// validated. Releases before the encoded character check stored such URLs,
// and a patch that leaves them alone must still apply.
func isStoredURL(ctx context.Context, value string) bool {
	stored, _ := ctx.Value(storedURLsKey{}).([]string)

	return slices.Contains(stored, value)
}

// validateCodeHostingURL rejects publisher CodeHosting URLs that point at
// non public hosts. The "http_url" tag already vets the scheme and overall
// shape. Here we only require the host to be a real FQDN, which
// excludes IP literals and single label hosts.
func validateCodeHostingURL(fl validator.FieldLevel) bool {
	parsed, err := url.Parse(fl.Field().String())
	if err != nil {
		return false
	}

	return hostValidator.Var(parsed.Hostname(), "fqdn") == nil
}

// validateNormalizedMax checks the length limit on the URL the API stores,
// not on the one the client sent. Normalization percent-encodes non ASCII
// letters, so a URL under the limit can grow past it, and every
// later PATCH, which validates the stored entity again, would refuse it.
func validateNormalizedMax(field validator.FieldLevel) bool {
	limit, err := strconv.Atoi(field.Param())
	if err != nil {
		panic("normalized_max needs an integer parameter, got " + field.Param())
	}

	return utf8.RuneCountInString(NormalizeURL(field.Field().String())) <= limit
}

func GenerateErrorDetails(validationErrors []ValidationError) string {
	errors := make([]string, 0, len(validationErrors))

	for _, validationError := range validationErrors {
		errors = append(errors, validationErrorDetail(validationError))
	}

	errorDetails := "invalid format: " + strings.Join(errors, ", ")

	return errorDetails
}

func validationErrorDetail(validationError ValidationError) string {
	details := map[string]string{
		"required":         " is required",
		"email":            " is not a valid email",
		"min":              " does not meet its size limits (too short)",
		"max":              " does not meet its size limits (too long)",
		"gt":               " does not meet its size limits (too few items)",
		"unique":           " contains duplicate items",
		"code_hosting_url": " is not a valid public http(s) URL",
		"webhook_url":      " must be a public https URL without credentials",
		"github_api_url":   " must be https://api.github.com/repos/{owner}/{repo}/dispatches for the github format",
	}

	if detail, ok := details[validationError.Rule]; ok {
		return validationError.Field + detail
	}

	return validationError.Field + " is invalid"
}

package cmd

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/o1egl/paseto"
	"github.com/publiccodeyml/open-catalog-api/internal/common"
	"github.com/spf13/cobra"
)

var (
	errInvalidKeyLength = errors.New("invalid key length")
	errNegativeExpiry   = errors.New("token expiry must not be negative")
)

func NewTokenCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:          "token",
		Short:        "Manage PASETO tokens",
		SilenceUsage: true,
		// cobra refuses unknown subcommands only on the root command, so a
		// mistyped one here would print the help and exit 0.
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}

	cmd.AddCommand(newTokenCreateCmd())

	return cmd
}

func newTokenCreateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:          "create",
		Short:        "Create a PASETO v2 token",
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE:         runTokenCreate,
	}

	cmd.Flags().String("key", "", "base64-encoded 32-byte symmetric key (defaults to PASETO_KEY, then a random key)")
	cmd.Flags().Duration("expiry", 365*24*time.Hour, "token expiry duration (0 = never expires)")

	cmd.Flags().Lookup("expiry").DefValue = "1 year"

	cmd.Flags().String("sub", "", "token subject, identifies the caller (optional)")

	return cmd
}

func runTokenCreate(cmd *cobra.Command, _ []string) error {
	keyStr, _ := cmd.Flags().GetString("key")
	expiry, _ := cmd.Flags().GetDuration("expiry")
	subject, _ := cmd.Flags().GetString("sub")

	if expiry < 0 {
		return errNegativeExpiry
	}

	keySource := "key"

	if keyStr == "" {
		keyStr = os.Getenv("PASETO_KEY")
		keySource = "PASETO_KEY"
	}

	var key []byte

	if keyStr == "" {
		key = make([]byte, common.SymmetricKeyLen)

		if _, err := rand.Read(key); err != nil {
			return fmt.Errorf("can't generate key: %w", err)
		}

		encoded := base64.StdEncoding.EncodeToString(key)

		fmt.Fprintf(os.Stderr, "No --key or PASETO_KEY set, generating random PASETO secret key: %s\n\n", encoded)
	} else {
		var err error

		key, err = base64.StdEncoding.DecodeString(keyStr)
		if err != nil {
			return fmt.Errorf("can't decode %s: %w", keySource, err)
		}

		if len(key) != common.SymmetricKeyLen {
			return fmt.Errorf("%w: must be %d bytes, got %d (%s)",
				errInvalidKeyLength, common.SymmetricKeyLen, len(key), keySource)
		}
	}

	now := time.Now().UTC()
	payload := paseto.JSONToken{
		IssuedAt: now,
		Subject:  subject,
	}

	if expiry > 0 {
		payload.Expiration = now.Add(expiry)
	}

	token, err := paseto.NewV2().Encrypt(key, payload, nil)
	if err != nil {
		return fmt.Errorf("can't create token: %w", err)
	}

	payloadJSON, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("can't marshal token payload: %w", err)
	}

	fmt.Fprintf(os.Stderr, "claims:\n%s\n\n", payloadJSON)
	fmt.Fprintf(os.Stderr, "token:\n")

	fmt.Fprintln(os.Stdout, token)

	fmt.Fprint(os.Stderr, "\npermissions:\n"+
		"   Authorizes every authenticated operation of the API.\n")

	return nil
}

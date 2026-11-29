// Package securitykey signs WebAuthn login challenges with a FIDO2 security key plugged in over USB, so logging in does not need a browser.
package securitykey

import (
	"context"
	"encoding/base64"
	json "encoding/json/v2"
	"errors"
	"strings"
	"time"

	"github.com/telesma-app/ctap/authenticator"
	"github.com/telesma-app/ctap/backend/hid"
	"github.com/telesma-app/ctap/credential"
	"github.com/telesma-app/ctap/protocol"
)

// defaultTimeout bounds the wait for a touch when the options do not set one.
const defaultTimeout = time.Minute

// requestOptions is the part of the stringified PublicKeyCredentialRequestOptions read to sign a challenge.
type requestOptions struct {
	PublicKey struct {
		Challenge        string              `json:"challenge"`
		Timeout          int64               `json:"timeout"`
		RPID             string              `json:"rpId"`
		AllowCredentials []allowedCredential `json:"allowCredentials"`
	} `json:"publicKey"`
}

// allowedCredential is a credential ID the relying party accepts, base64url-encoded.
type allowedCredential struct {
	ID string `json:"id"`
}

// clientData is the CollectedClientData a browser would build; the key only signs its hash, so it is built here.
type clientData struct {
	Type        string `json:"type"`
	Challenge   string `json:"challenge"`
	Origin      string `json:"origin"`
	CrossOrigin bool   `json:"crossOrigin"`
}

// assertion is PublicKeyCredential.toJSON() for an assertion, with every binary field base64url-encoded.
type assertion struct {
	ID                      string          `json:"id"`
	RawID                   string          `json:"rawId"`
	Type                    string          `json:"type"`
	AuthenticatorAttachment string          `json:"authenticatorAttachment"`
	Response                assertionResult `json:"response"`
	ClientExtensionResults  struct{}        `json:"clientExtensionResults"`
}

type assertionResult struct {
	ClientDataJSON    string `json:"clientDataJSON"`
	AuthenticatorData string `json:"authenticatorData"`
	Signature         string `json:"signature"`
	UserHandle        string `json:"userHandle,omitempty"`
}

// Assert signs the stringified request options for origin with the security key the user touches, unlocking it with pin when it is not empty.
// It returns the stringified credential, e.g. {"id":"...","type":"public-key","response":{...}}.
func Assert(origin, options, pin string) (string, error) {
	var opts requestOptions
	if err := json.Unmarshal([]byte(options), &opts); err != nil {
		return "", err
	}
	publicKey := opts.PublicKey

	allowList, err := decodeAllowList(publicKey.AllowCredentials)
	if err != nil {
		return "", err
	}

	// Re-encode the challenge so clientDataJSON carries it unpadded, as browsers do.
	challenge, err := decode(publicKey.Challenge)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(clientData{"webauthn.get", encode(challenge), origin, false})
	if err != nil {
		return "", err
	}

	timeout := defaultTimeout
	if publicKey.Timeout > 0 {
		timeout = time.Duration(publicKey.Timeout) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	device, err := authenticator.Select(ctx, hid.Enumerate)
	if err != nil {
		return "", err
	}
	defer device.Close()

	// A PIN token proves user verification; without one the key only checks for a touch.
	var token []byte
	if pin != "" {
		token, err = device.GetPinUvAuthTokenUsingPIN(ctx, pin, protocol.PermissionGetAssertion, publicKey.RPID)
		if err != nil {
			return "", err
		}
	}

	presence := map[protocol.Option]bool{protocol.OptionUserPresence: true}
	for resp, err := range device.GetAssertion(ctx, token, publicKey.RPID, data, allowList, nil, presence) {
		if err != nil {
			return "", err
		}
		return marshalAssertion(resp, allowList, data)
	}
	return "", errors.New("security key returned no assertion")
}

// decodeAllowList turns the allowed credential IDs into the descriptors the key matches against.
func decodeAllowList(creds []allowedCredential) ([]credential.PublicKeyCredentialDescriptor, error) {
	allowList := make([]credential.PublicKeyCredentialDescriptor, 0, len(creds))
	for _, cred := range creds {
		id, err := decode(cred.ID)
		if err != nil {
			return nil, err
		}
		allowList = append(allowList, credential.PublicKeyCredentialDescriptor{
			Type: credential.PublicKeyCredentialTypePublicKey,
			ID:   id,
		})
	}
	return allowList, nil
}

func marshalAssertion(resp protocol.AuthenticatorGetAssertionResponse, allowList []credential.PublicKeyCredentialDescriptor, data []byte) (string, error) {
	// The key may leave out the credential ID when the allow list names a single one.
	id := resp.Credential.ID
	if len(id) == 0 && len(allowList) == 1 {
		id = allowList[0].ID
	}

	result := assertionResult{
		ClientDataJSON:    encode(data),
		AuthenticatorData: encode(resp.AuthDataRaw),
		Signature:         encode(resp.Signature),
	}
	if resp.User != nil {
		result.UserHandle = encode(resp.User.ID)
	}

	b, err := json.Marshal(assertion{
		ID:                      encode(id),
		RawID:                   encode(id),
		Type:                    string(credential.PublicKeyCredentialTypePublicKey),
		AuthenticatorAttachment: "cross-platform",
		Response:                result,
	})
	return string(b), err
}

func encode(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

// decode reads base64url with or without padding.
func decode(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

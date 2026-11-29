package securitykey

import (
	"bytes"
	json "encoding/json/v2"
	"testing"

	"github.com/telesma-app/ctap/credential"
	"github.com/telesma-app/ctap/protocol"
)

func TestDecode(t *testing.T) {
	for _, s := range []string{"AQI", "AQI="} {
		t.Run(s, func(t *testing.T) {
			got, err := decode(s)
			if err != nil || !bytes.Equal(got, []byte{1, 2}) {
				t.Fatalf("decode(%q) = %v, %v", s, got, err)
			}
		})
	}
}

func TestMarshalAssertion(t *testing.T) {
	allowList := []credential.PublicKeyCredentialDescriptor{{ID: []byte{1, 2}}}
	resp := protocol.AuthenticatorGetAssertionResponse{AuthDataRaw: []byte{3}, Signature: []byte{4}}

	s, err := marshalAssertion(resp, allowList, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	var got assertion
	if err := json.Unmarshal([]byte(s), &got); err != nil {
		t.Fatal(err)
	}

	t.Run("the only allowed credential stands in for a missing ID", func(t *testing.T) {
		if got.ID != "AQI" || got.RawID != "AQI" {
			t.Fatalf("id = %q, rawId = %q", got.ID, got.RawID)
		}
	})
	t.Run("binary fields are unpadded base64url", func(t *testing.T) {
		if got.Response.ClientDataJSON != "e30" || got.Response.AuthenticatorData != "Aw" || got.Response.Signature != "BA" {
			t.Fatalf("response = %+v", got.Response)
		}
	})
}

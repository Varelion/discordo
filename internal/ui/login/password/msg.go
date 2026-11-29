package password

import (
	"errors"

	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/utils/httputil"
	"github.com/ayn2op/discordo/internal/http"
	"github.com/ayn2op/discordo/internal/securitykey"
	"github.com/ayn2op/tview"
)

type TokenMsg string

// inputMsg is the text and cursor that typing in an input left.
type inputMsg struct {
	text   string
	cursor int
}

type (
	loginMsg    inputMsg
	passwordMsg inputMsg
	codeMsg     inputMsg
	focusMsg    focus
	hoverMsg    bool
	submitMsg   struct{}
)

// mfaMsg carries the ticket Discord returned so the code entered next can complete the login.
type mfaMsg struct {
	method          mfaMethod
	ticket          string
	loginInstanceID string
}

// securityKeyMsg carries the ticket and the WebAuthn challenge Discord returned so a security key can complete the login.
type securityKeyMsg struct {
	ticket          string
	loginInstanceID string
	options         string
}

// loginResponse adds the WebAuthn challenge that arikawa's LoginResponse does not decode.
type loginResponse struct {
	api.LoginResponse
	WebAuthn string `json:"webauthn"`
}

// loginClient builds the REST client used for the unauthenticated login requests.
func loginClient() *api.Client {
	headers := http.Headers()
	headers.Set("Referer", "https://discord.com/login")

	client := http.NewClient("")
	client.OnRequest = append(client.OnRequest, httputil.WithHeaders(headers))
	return client
}

func submitLogin(login, password string) tview.Cmd {
	return func() tview.Msg {
		client := loginClient()

		loginResp, err := requestLogin(client, login, password)
		if err != nil {
			return err
		}
		if loginResp.Token != "" {
			return TokenMsg(loginResp.Token)
		}
		if !loginResp.MFA {
			return errors.New("login response did not include a token")
		}

		if loginResp.WebAuthn != "" && !loginResp.TOTP && !loginResp.SMS {
			return securityKeyMsg{loginResp.Ticket, loginResp.LoginInstanceID, loginResp.WebAuthn}
		}
		if loginResp.SMS && !loginResp.TOTP {
			if _, err := client.SendMFASMS(loginResp.Ticket); err != nil {
				return err
			}
			return mfaMsg{mfaMethodSMS, loginResp.Ticket, loginResp.LoginInstanceID}
		}
		// Either an authenticator is set up, or only a backup code is available; both go through the TOTP endpoint.
		return mfaMsg{mfaMethodTOTP, loginResp.Ticket, loginResp.LoginInstanceID}
	}
}

func verifyMFACode(method mfaMethod, code, ticket, loginInstanceID string) tview.Cmd {
	return func() tview.Msg {
		client := loginClient()

		verify := client.TOTP
		if method == mfaMethodSMS {
			verify = client.SMS
		}

		loginResp, err := verify(code, ticket, loginInstanceID)
		if err != nil {
			return err
		}
		if loginResp.Token == "" {
			return errors.New("login response did not include a token")
		}
		return TokenMsg(loginResp.Token)
	}
}

// requestLogin mirrors arikawa's Login but keeps the WebAuthn challenge.
func requestLogin(client *api.Client, login, password string) (*loginResponse, error) {
	body := struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}{login, password}
	return client.RequestJSON[*loginResponse]("POST", api.EndpointLogin, httputil.WithJSONBody(body))
}

// verifySecurityKey signs the challenge with the security key, unlocked with pin when it has one, and trades the signature for a token.
func verifySecurityKey(pin, options, ticket, loginInstanceID string) tview.Cmd {
	return func() tview.Msg {
		code, err := securitykey.Assert(api.BaseEndpoint, options, pin)
		if err != nil {
			return err
		}

		body := struct {
			Code            string `json:"code"`
			Ticket          string `json:"ticket"`
			LoginInstanceID string `json:"login_instance_id"`
		}{code, ticket, loginInstanceID}
		loginResp, err := loginClient().RequestJSON[*api.LoginResponse]("POST", api.EndpointMFA+"webauthn", httputil.WithJSONBody(body))
		if err != nil {
			return err
		}
		if loginResp.Token == "" {
			return errors.New("login response did not include a token")
		}
		return TokenMsg(loginResp.Token)
	}
}

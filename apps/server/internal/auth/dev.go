package auth

import (
	"context"
	"net/url"
)

// DevLogin is the username used by the Dev provider.
const DevLogin = "dev"

// DevEntry is the allowlist entry for the Dev provider: it names the id, like any user that
// signs in for the first time.
const DevEntry = DevLogin + ":dev"

// Dev is a provider for local development whose "provider page" redirects straight back to the
// callback, through the normal state check and session handling. It signs anyone in, so only
// enable it on localhost (config enforces this for DEV_LOGIN) and with Service.LoopbackOnly.
type Dev struct{}

// Name implements Provider.
func (Dev) Name() string { return "dev" }

// AuthCodeURL implements Provider.
func (Dev) AuthCodeURL(state, redirectURI, _ string) string {
	return redirectURI + "?" + url.Values{"code": {"dev"}, "state": {state}}.Encode()
}

// Identify implements Provider.
func (Dev) Identify(context.Context, string, string, string) (Identity, error) {
	return Identity{ID: "dev", Login: DevLogin}, nil
}

package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

const resourceMetadataPath = "/.well-known/oauth-protected-resource"

// OAuthConfig makes the mount an OAuth protected resource. Resource is the
// canonical public HTTPS URL, including the path exposed by any reverse proxy.
// Scopes are advertised to clients and all are required on every MCP request.
type OAuthConfig struct {
	Resource             string
	AuthorizationServers []string
	Scopes               []string
	VerifyToken          TokenVerifier
}

// VerifiedToken contains claims authenticated by the application.
type VerifiedToken struct {
	Principal
	Audiences  []string
	Scopes     []string
	Expiration time.Time
}

// TokenVerifier checks that token is an active access token from a trusted
// issuer (including signature or introspection and applicable issuer checks).
// It receives the expected resource and must return the token's authenticated
// audiences, scopes and expiration. Netman requires an exact audience match.
type TokenVerifier func(ctx context.Context, token, resource string) (VerifiedToken, error)

type oauthMount struct {
	metadata      http.Handler
	metadataURL   *url.URL
	requireBearer func(http.Handler) http.Handler
}

var oauthScope = regexp.MustCompile(`^[\x21\x23-\x5B\x5D-\x7E]+$`)

var bearerHeader = regexp.MustCompile(`^(?i:bearer) +[a-zA-Z0-9._~+/-]+=*$`)

func malformedBearer(values []string) bool {
	if len(values) != 1 {
		return len(values) > 1
	}
	value := strings.Trim(values[0], " \t")
	fields := strings.FieldsFunc(value, func(r rune) bool { return unicode.IsSpace(r) || r == ',' })
	return len(fields) != 0 && strings.EqualFold(fields[0], "Bearer") && !bearerHeader.MatchString(value)
}

func (o *oauthMount) checkAPIPattern(pattern string) error {
	if !strings.HasPrefix(pattern, "/") {
		return fmt.Errorf("netman/mcp: expected an api path pattern, got %q", pattern)
	}
	mux, err := patternMux(pattern)
	if err != nil {
		return err
	}
	for _, metadataPath := range []string{resourceMetadataPath, o.metadataURL.Path} {
		r := &http.Request{Method: http.MethodGet, URL: &url.URL{Path: metadataPath}}
		if _, matched := mux.Handler(r); matched != "" {
			return fmt.Errorf("netman/mcp: oauth metadata path %q conflicts with api route %q", metadataPath, pattern)
		}
	}
	return nil
}

func buildOAuth(cfg OAuthConfig, mount string) (*oauthMount, error) {
	resource := oauthURL(cfg.Resource)
	if resource == nil || resource.Path == "" || path.Clean(resource.Path) != resource.Path ||
		resource.RawPath != "" || resource.Path == resourceMetadataPath || mount == resourceMetadataPath {
		return nil, errors.New("netman/mcp: oauth resource requires a canonical public https url with a mount path")
	}
	if cfg.VerifyToken == nil || len(cfg.AuthorizationServers) == 0 {
		return nil, errors.New("netman/mcp: oauth requires a token verifier and authorization servers")
	}
	issuers := slices.Clone(cfg.AuthorizationServers)
	for _, issuer := range issuers {
		if oauthURL(issuer) == nil {
			return nil, errors.New("netman/mcp: oauth authorization servers must be https issuer urls")
		}
	}
	scopes := slices.Clone(cfg.Scopes)
	for _, scope := range scopes {
		if !oauthScope.MatchString(scope) {
			return nil, errors.New("netman/mcp: invalid oauth scope")
		}
	}
	metadataURL := *resource
	metadataURL.Path = resourceMetadataPath + resource.Path
	if mount == metadataURL.Path {
		return nil, errors.New("netman/mcp: oauth metadata conflicts with the mount path")
	}
	verify := func(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		verified, err := cfg.VerifyToken(ctx, token, cfg.Resource)
		if err != nil || verified.Actor == "" || !slices.Contains(verified.Audiences, cfg.Resource) {
			return nil, auth.ErrInvalidToken
		}
		return &auth.TokenInfo{
			UserID: verified.Actor, Scopes: verified.Scopes, Expiration: verified.Expiration,
			Extra: map[string]any{"principal": verified.Principal},
		}, nil
	}
	return &oauthMount{
		metadata: auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
			Resource: cfg.Resource, AuthorizationServers: issuers, ScopesSupported: scopes,
			BearerMethodsSupported: []string{"header"},
		}),
		metadataURL: &metadataURL,
		requireBearer: auth.RequireBearerToken(verify, &auth.RequireBearerTokenOptions{
			ResourceMetadataURL: metadataURL.String(), Scopes: scopes,
		}),
	}, nil
}

func oauthURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.ForceQuery || u.RawQuery != "" || strings.Contains(raw, "#") || u.String() != raw {
		return nil
	}
	return u
}

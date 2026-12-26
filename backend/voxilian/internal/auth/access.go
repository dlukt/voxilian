package auth

import (
	"context"
	"crypto/rsa"
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/lestrrat-go/jwx/v4/jwa"
	"github.com/lestrrat-go/jwx/v4/jwk"
)

// AccessConfig pins the resource audience and the authorized party
// separately. Both are administrator-provided identifiers.
type AccessConfig struct {
	ValidatorConfig
	ClientID string
	// After schedules background refresh. Defaults to time.After.
	After func(time.Duration) <-chan time.Time
}

type AccessValidator struct {
	cfg     AccessConfig
	current atomic.Pointer[signingSnapshot]
	running atomic.Bool
}

const fetchTimeout = 5 * time.Second

func trustedEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.Contains(raw, "#") || u.RawQuery != "" || u.ForceQuery {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	addr, err := netip.ParseAddr(u.Hostname())
	return err == nil && u.Scheme == "http" && addr.IsLoopback()
}

// Validate checks trust settings without performing a network request.
func (c AccessConfig) Validate() error {
	if !trustedEndpoint(c.Issuer) || !trustedEndpoint(c.JWKSURL) || strings.TrimSpace(c.Audience) == "" || strings.TrimSpace(c.ClientID) == "" || c.ClientID == c.Audience {
		return errors.New("auth: expected trusted issuer and JWKS URLs and distinct API and client IDs")
	}
	return nil
}

func NewAccessValidator(ctx context.Context, c AccessConfig) (*AccessValidator, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if c.Clock == nil {
		c.Clock = systemClock{}
	}
	if c.After == nil {
		c.After = time.After
	}
	v, err := fetchAccessKeys(ctx, c)
	if err != nil {
		return nil, err
	}
	a := &AccessValidator{cfg: c}
	a.current.Store(&signingSnapshot{v, c.Clock.Now()})
	return a, nil
}

func fetchAccessKeys(ctx context.Context, c AccessConfig) (*JWKSValidator, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	v, err := NewJWKSValidator(ctx, c.ValidatorConfig)
	if err != nil {
		return nil, err
	}
	v.keys, err = verificationKeys(v.keys)
	if err != nil {
		return nil, err
	}
	v.clientID = c.ClientID
	return v, nil
}

// Select usable public signature keys from a mixed Keycloak JWKS.
// Never infer a verification algorithm from the presented token.
func verificationKeys(all jwk.Set) (jwk.Set, error) {
	out := jwk.NewSet()
	for i := range all.Len() {
		key, ok := all.Key(i)
		if !ok {
			continue
		}
		alg, ok := key.Algorithm()
		if !ok || alg != jwa.RS256() {
			continue
		}
		if use, ok := key.KeyUsage(); ok && use != string(jwk.ForSignature) {
			continue
		}
		if ops, ok := key.KeyOps(); ok && (len(ops) != 1 || ops[0] != jwk.KeyOpVerify) {
			continue
		}
		id, ok := key.KeyID()
		if !ok || strings.TrimSpace(id) == "" {
			return nil, errors.New("auth: missing signing key ID")
		}
		if _, ok := out.LookupKeyID(id); ok {
			return nil, errors.New("auth: duplicate signing key ID")
		}
		private, err := jwk.IsPrivateKey(key)
		if err != nil || private || key.Validate() != nil {
			return nil, errors.New("auth: invalid public signing key")
		}
		pub, err := jwk.Export[*rsa.PublicKey](key)
		if err != nil || pub == nil || pub.N == nil || pub.N.BitLen() < 2048 {
			return nil, errors.New("auth: expected public RSA signing key of at least 2048 bits")
		}
		if err := out.AddKey(key); err != nil {
			return nil, err
		}
	}
	if out.Len() == 0 {
		return nil, errors.New("auth: no usable signing keys")
	}
	return out, nil
}

var compactAccess = regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`)

func (v *AccessValidator) Validate(ctx context.Context, token string) (Identity, error) {
	if len(token) == 0 || len(token) > proto.MaxAccessTokenBytes || !compactAccess.MatchString(token) {
		return Identity{}, ErrInvalidToken
	}
	// A rotation may finish during verification. Re-evaluate once
	// against that published set. Never re-fetch on a token error.
	for range 2 {
		snap := v.current.Load()
		if !v.usable(snap) {
			return Identity{}, ErrKeysUnavailable
		}
		id, err := snap.validator.Validate(ctx, token)
		if snap != v.current.Load() {
			continue
		}
		if !v.usable(snap) {
			return Identity{}, ErrKeysUnavailable
		}
		if err != nil {
			return Identity{}, ErrInvalidToken
		}
		return id, nil
	}
	return Identity{}, ErrKeysUnavailable
}

// Require the whole role array to be well-formed before granting the
// operator bit. Realm roles and roles for other clients are irrelevant.
func operatorRole(raw any, audience string) bool {
	clients, _ := raw.(map[string]any)
	api, _ := clients[audience].(map[string]any)
	roles, _ := api["roles"].([]any)
	admin := false
	for _, value := range roles {
		role, ok := value.(string)
		if !ok || role == "" {
			return false
		}
		admin = admin || role == "vox-admin"
	}
	return admin
}

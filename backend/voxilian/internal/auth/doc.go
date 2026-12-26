// Package auth verifies Keycloak access JWTs (spec D6/§11). Start
// AccessValidator.Run with the server to rotate its immutable JWKS
// snapshots. Validation itself never performs network I/O. The
// gateway maps a verified subject to a game account on login.
package auth

package oidctest

import (
	"crypto/x509"
	"errors"
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/simtest"
)

func TestIsolatedHTTPSRealm(t *testing.T) {
	lab := simtest.NewReleaseLab(t)
	realm := StartTLS(t, "../../deploy/keycloak/voxilian-realm.json", lab)
	if !strings.HasPrefix(realm.Issuer, "https://127.0.0.1:") || realm.JWKSURL != realm.Issuer+"/protocol/openid-connect/certs" {
		t.Fatal("unexpected HTTPS discovery")
	}
	// A browser outside this lab has no trust path to its issuer.
	if res, err := newBrowser(t).Get(realm.JWKSURL); err == nil {
		res.Body.Close()
		t.Fatal("untrusted endpoint accepted")
	} else {
		var untrusted x509.UnknownAuthorityError
		if !errors.As(err, &untrusted) {
			t.Fatal("expected an untrusted certificate")
		}
	}
	player := realm.Login(t, Player)
	if player.Subject == "" || player.RefreshToken == "" {
		t.Fatal("missing player grant")
	}
	renewed := realm.Refresh(t, player.RefreshToken)
	if renewed.AccessToken == "" || renewed.IDToken == "" {
		t.Fatal("missing refreshed credentials")
	}
}

package auth_test

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"
)

func TestKeycloakRealmContract(t *testing.T) {
	raw, err := os.ReadFile("../../deploy/keycloak/voxilian-realm.json")
	if err != nil {
		t.Fatal(err)
	}
	var realm map[string]any
	if err = json.Unmarshal(raw, &realm); err != nil {
		t.Fatal(err)
	}
	check := func(row map[string]any, fields map[string]any) {
		t.Helper()
		for k, want := range fields {
			if !reflect.DeepEqual(row[k], want) {
				t.Errorf("%s = %v, want %v", k, row[k], want)
			}
		}
	}
	check(realm, map[string]any{"realm": "voxilian", "enabled": true, "sslRequired": "external", "defaultSignatureAlgorithm": "RS256", "accessTokenLifespan": float64(300), "revokeRefreshToken": true, "refreshTokenMaxReuse": float64(0)})
	var inspect func(any)
	inspect = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, n := range x {
				if slices.Contains([]string{"users", "credentials", "secret", "privateKey", "privateKeyPem", "smtpServer", "password", "identityProviders"}, k) {
					t.Fatalf("deployment field %q in portable realm", k)
				}
				inspect(n)
			}
		case []any:
			for _, n := range x {
				inspect(n)
			}
		}
	}
	inspect(realm)
	clients := map[string]map[string]any{}
	for _, v := range realm["clients"].([]any) {
		row := v.(map[string]any)
		name := row["clientId"].(string)
		check(row, map[string]any{"protocol": "openid-connect", "enabled": true, "implicitFlowEnabled": false, "directAccessGrantsEnabled": false, "serviceAccountsEnabled": false, "fullScopeAllowed": false})
		if clients[name] != nil {
			t.Fatal("duplicate client", name)
		}
		clients[name] = row
	}
	if len(clients) != 2 {
		t.Fatal("unexpected clients")
	}
	game := clients["voxilian-game"]
	check(game, map[string]any{"publicClient": true, "standardFlowEnabled": true, "redirectUris": []any{"http://127.0.0.1"}, "webOrigins": []any{}, "optionalClientScopes": []any{"offline_access"}})
	check(game["attributes"].(map[string]any), map[string]any{"pkce.code.challenge.method": "S256", "oauth2.device.authorization.grant.enabled": "false", "oidc.ciba.grant.enabled": "false"})
	if _, ok := game["attributes"].(map[string]any)["access.token.lifespan"]; ok {
		t.Fatal("game must inherit the realm access token lifetime")
	}
	for _, scope := range []string{"basic", "profile", "email", "roles"} {
		if !slices.Contains(game["defaultClientScopes"].([]any), any(scope)) {
			t.Errorf("missing scope %s", scope)
		}
	}
	audience := false
	for _, m := range game["protocolMappers"].([]any) {
		row := m.(map[string]any)
		if row["protocolMapper"] == "oidc-audience-mapper" {
			audience = true
			check(row["config"].(map[string]any), map[string]any{"included.client.audience": "voxilian-server", "id.token.claim": "false", "access.token.claim": "true"})
		}
	}
	if !audience {
		t.Fatal("ordinary players need the API audience")
	}
	check(clients["voxilian-server"], map[string]any{"bearerOnly": true, "publicClient": false, "standardFlowEnabled": false})
	roles := realm["roles"].(map[string]any)["client"].(map[string]any)["voxilian-server"].([]any)
	if len(roles) != 1 || roles[0].(map[string]any)["name"] != "vox-admin" {
		t.Fatal("missing operator role")
	}
	if _, ok := realm["defaultRoles"]; ok {
		t.Fatal("realm must not grant privileges by default")
	}
}

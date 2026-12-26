# Voxilian identity provider

Use this import to initialize an empty realm. Keep user accounts,
credentials, signing keys, email settings and hostnames outside the
repository. Configure those through the identity provider.

## Local verification

From `backend/voxilian/`, with Docker, run the disposable development
server on loopback.

```sh
docker run --rm --publish 127.0.0.1:8180:8080 \
  --mount "type=bind,src=$PWD/deploy/keycloak/voxilian-realm.json,dst=/opt/keycloak/data/import/voxilian-realm.json,readonly" \
  quay.io/keycloak/keycloak:26.8.3 start-dev --import-realm
```

Check the issuer and public keys in the
[local OpenID configuration](http://127.0.0.1:8180/realms/voxilian/.well-known/openid-configuration).
An initial import contains no login accounts. Use a disposable test
fixture for automated login. Keep development mode local. For a hosted
installation use a supported, patched Keycloak release with HTTPS,
persistent storage and operator-managed secrets.

Keycloak [startup import](https://www.keycloak.org/server/importExport)
skips a realm that already exists. Review and apply changes to an
existing installation through its administration process. Restarting
the game server does not migrate a realm.

To run the disposable login checks from `backend/voxilian/`, use

```sh
go test -count=1 -v ./internal/oidctest
```

The test imports its own realm with two temporary accounts and random
credentials. Both users receive the realm role `offline_access` so they
can request offline refresh. Only the operator receives `vox-admin`.
Check this [offline-access role and client scope](https://www.keycloak.org/docs/latest/server_admin/index.html#_offline-access)
when provisioning accounts in an existing realm.

## Client settings

| Setting | Value |
| --- | --- |
| Local issuer | `http://127.0.0.1:8180/realms/voxilian` |
| Local key set | `http://127.0.0.1:8180/realms/voxilian/protocol/openid-connect/certs` |
| Public client | `voxilian-game` |
| Flow | Authorization code with PKCE S256 |
| Requested scopes | `openid profile email offline_access` |
| API audience | `voxilian-server` |
| Access lifetime | 300 seconds |
| Operator role | `voxilian-server` → `vox-admin` |

For each login bind an ephemeral port on IPv4 loopback, use
`http://127.0.0.1:<port>` for both steps, and register only the
[Keycloak native loopback URI](https://www.keycloak.org/securing-apps/oidc-layers).
Generate a new verifier, state and nonce. Check state before exchange
and validate the signed ID token and nonce at the client. Send only
the access token to the game. Store the replacement refresh credential
in platform-secure storage after each refresh.

The audience mapper includes the API for ordinary users. The role
scope mapping lets the client present an operator role only when the
account has that assignment. Verify this distinction in the
[Keycloak administration console](https://www.keycloak.org/docs/latest/server_admin/index.html)
when reviewing access.

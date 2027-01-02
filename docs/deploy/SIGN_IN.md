# Sign-in on a real host

People and apps sign in with an OpenID Connect provider you choose. NoEMR
does not run its own accounts or passwords. The local issuer in the
development stack refuses to start outside `ENVIRONMENT=local`.

## What NoEMR checks

`NOEMR_OIDC_ISSUERS` lists `issuer_url|audience` entries, separated by commas.
When the API and MCP server start, they fetch each issuer's discovery document
and signing keys. On every request they check the bearer token's signature,
`iss`, `aud` (it must contain the audience) and expiry. NoEMR stores the
issuer and subject (`sub`) as a principal, never the token. The same person
at two issuers counts as two principals.

Deleting a record needs a recent sign-in. The token's `auth_time` (or `iat`)
must be within 10 minutes, so the app has to send the person through sign-in
again before it asks to delete.

Issuers must use https. Plain http is accepted only on localhost.

## Keycloak

1. Create a realm, for example `noemr`, and a public client `noemr-app`
   with the authorization code flow and PKCE.
2. Add an audience mapper to the client: Client scopes, then dedicated scope,
   then Add mapper, then Audience, with `noemr-app` included in the access
   token. This way access tokens carry the audience too.
3. Set `NOEMR_OIDC_ISSUERS=https://auth.example.org/realms/noemr|noemr-app`.

## Auth0

1. Create an API with the identifier `https://api.example.org`.
2. Create a Single Page or Native application, and have it request that
   audience.
3. Set `NOEMR_OIDC_ISSUERS=https://<tenant>.auth0.com/|https://api.example.org`.
   The issuer ends with `/`, as Auth0 writes it in its tokens.

## Google

1. In Google Cloud, go to APIs & Services, then Credentials, and create an
   OAuth client ID.
2. Send the ID token, not the access token. Google access tokens are not JWTs.
3. Set `NOEMR_OIDC_ISSUERS=https://accounts.google.com|<client-id>.apps.googleusercontent.com`.

## Microsoft Entra ID

Use the v2.0 issuer for your tenant,
`https://login.microsoftonline.com/<tenant-id>/v2.0`, with the application
(client) ID as the audience, and send the ID token.

## More than one provider

List several entries:

```
NOEMR_OIDC_ISSUERS=https://accounts.google.com|abc.apps.googleusercontent.com,https://auth.example.org/realms/noemr|noemr-app
```

## MCP clients

Set `NOEMR_MCP_PUBLIC_URL` to the MCP server's public URL. The MCP server
then publishes OAuth protected resource metadata naming your issuers, so MCP
clients can sign people in themselves. System tokens in `MCP_TOKENS` are for
agents that act for an organization.

# noemr command line

`cmd/noemr` is a thin layer over the [HTTP API](api/API.md), built on the Go client (`pkg/client`). It holds no rules of its own: the server decides every request, exactly as for any other client.

```bash
make build-noemr                      # or: go build -o bin/noemr ./cmd/noemr
export NOEMR_URL=http://localhost:8086
export NOEMR_TOKEN=...                # a sign-in token, or a system key
bin/noemr help
```

Locally, `scripts/dev-up.sh` runs a sign-in issuer for development only (`cmd/dev-signin`, `localhost:8087`): `export NOEMR_TOKEN=$(curl -s "$NOEMR_SIGNIN_URL/token?name=alice")` signs in as alice for an hour. It refuses to start unless `ENVIRONMENT=local`, listens on 127.0.0.1 only, and its key lives in memory, so tokens stop working when it restarts. A real host lists its own OpenID Connect issuers in `NOEMR_OIDC_ISSUERS`; plain `http` issuers are accepted only on the loopback interface.

The token is read only from `NOEMR_TOKEN`, never from a flag, so it stays out of shell history and process lists. Passphrases and passcodes are read from files (`--passphrase-file`, `--passcode-file`) for the same reason. Files the command writes (`download`, `export`, `open --save`) are created readable by their owner only and never replace an existing file.

| Commands | Who |
|---|---|
| `me`, `records`, `start`, `name` | `me`, `start` and `name` need sign-in |
| `facts`, `summary`, `documents`, `document`, `download`, `upload`, `review`, `tags` | anyone the record's grant or key allows; `review` needs sign-in |
| `grants`, `grant`, `revoke`, `log`, `inbox`, `accept` | the signed-in owner or custodian |
| `share`, `shares`, `unshare` | the signed-in owner or custodian |
| `open` | anyone with the share ID, the key and the passcode; no token |
| `export`, `fhir`, `import`, `delete`, `cancel-delete`, `remove` | the signed-in owner or custodian; `delete` and `remove` need `--yes` |

`noemr open` asks the server for the encrypted copy and decrypts it on the viewer's machine with the key; the key is never sent. Output is plain text. Source wording is printed on one line as data.

Exit status: 0 success, 1 refused or failed (the server's message and code are printed), 2 a usage error.

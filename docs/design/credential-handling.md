# Credential handling

- **Status:** shipped, 2026-12-12
- **Spike scripts:** `.tmp/creds-spikes/` (gitignored, throwaway, rerun with `go run`)
- **Shipped as:** [credential leaks](../history/000042-credential-leaks.md),
  [credential sources](../history/000043-credential-sources.md),
  [keychain source](../history/000044-keychain-source.md),
  [password prompt](../history/000045-password-prompt.md),
  [TLS config](../history/000046-tls-config.md),
  [config diagnostics](../history/000047-config-diagnostics.md)

## Decision

1. **Do not build a secret store.** Read credentials from sources the vendors and
   the platform already define, in a fixed order, and fail with a message that
   names every source that was tried.
2. **Keep `connection_string` as the identity and transport skeleton.** It carries
   host, port, database, user, and vendor options. A password may still live in it
   for one-off use. The `--password` flag does not exist.
3. **Inject credentials into the parsed driver config, never into the DSN string.**
   `pgx.ParseConfig` returns a `*pgconn.Config` with a `Password` field, and
   `mysql.ParseDSN` returns a `*mysql.Config` with `Passwd`. Setting those fields
   was measured to deliver the password byte-for-byte, including `p@ss:w/rd#$x`.
   Re-emitting a DSN string is unnecessary and is where escaping bugs live.
4. **The documented credential path is vendor-neutral; vendor ambient files are a
   compatibility fallback.** pgx already implements `PGPASSWORD`, `PGUSER`,
   `PGPASSFILE`, and `~/.pgpass`, and `go-sql-driver` implements none of them. If
   the README taught those two mechanisms it would teach an asymmetry, because
   `~/.pgpass` resolves per host, port, database, and user while `~/.my.cnf
   [client]` holds one user and password. Document `password_env`, the keychain,
   the helper, and the prompt first, and resolve vendor files underneath so that a
   user whose `psql` or `mysql` already works does not have to learn a third
   mechanism. The "no credential found" error names both groups of sources.
5. **Add four explicit, named credential sources.** `password_env` (one variable),
   `password_file` (a 0600 file, refused when the mode is looser),
   `password_keyring` (OS keychain), and `credential_helper` (a command whose
   stdout is the secret, the git pattern). Never interpolate `${VAR}` inside
   `connection_string`.
6. **Redact before anything renders.** One `db.RedactDSN` function feeds the status
   bar, wrapped errors, and any future log line. A property test owns the claim.
7. **TLS is schema, not a query-string afterthought.** A small vendor-neutral block
   maps to each driver's TLS config, with `disable | require | verify-full` and an
   optional CA. Defaults stay exactly where the drivers put them, and datacow adds
   no warning of its own; the block is the only way to change the behavior.

## What was measured

Platform for the process and keychain observations: macOS 15, arm64, Go 1.27.3.
Databases: the `docker-compose.dev.yml` Postgres 16 and MySQL from `make seed`.

| # | Question | Result |
|---|---|---|
| 1 | Does pgx resolve credentials from the environment? | **Yes.** `PGPASSWORD` and `PGUSER` work with no password in the DSN. `PGPASSFILE` and `~/.pgpass` work. Precedence is explicit DSN > `PGPASSWORD` > passfile. |
| 1b | Can one credential source serve several datasources? | **Per datasource for `~/.pgpass` only.** One passfile resolved four different DSNs to four different passwords by host, port, database, and user, with `*` wildcards, in a single process. `PGPASSWORD` is one global value and overrides every passfile entry. `~/.my.cnf [client]` and `MYSQL_PWD` are global too. |
| 2 | Does `go-sql-driver` resolve credentials from the environment? | **No.** With only `MYSQL_PWD` or only `~/.my.cnf [client]`, the driver sends no password (`using password: NO`). |
| 3 | Cross-tool parity today | Postgres **parity**: `psql` and `datacow` both connect with only `~/.pgpass`. MySQL **broken**: `mysql` connects with only `~/.my.cnf`, `datacow` fails. |
| 4 | Status bar secret leak | **Leak.** `parseConnLabel` (`internal/tui/app.go:1203`) returns the raw string when `url.Parse` finds no host. A native MySQL DSN `datacow:secret@tcp(...)` and any unparseable DSN render the password. |
| 5 | Error secret leak | **Leak** for `mysql://` parse errors. `url.Parse` echoes the input and `db.Connect` wraps it (`connect.go:31`). pgx redacts its own parse errors to `xxxxx`; driver auth errors on both vendors are clean. |
| 6 | Config file permissions | **Leak.** `config.Save` (`config.go:98`) writes `0644`. Saving a perspective on a `0600` config downgrades it to `0644` with the plaintext password intact. Reproduced with umask `022`. |
| 7 | argv exposure | **Exposed on this host.** A non-root process could read the full argv of root-owned processes. Any password in `--connection-string` is visible to every local user for the life of the process. |
| 8 | Password prompt without a TTY | **Fails fast, no hang.** `ReadPassword` on a pipe returns `inappropriate ioctl`; opening `/dev/tty` with no controlling terminal returns `device not configured`. On a pty both work, and `/dev/tty` works even when stdin is redirected. Bubble Tea v2.2.0 ships `tea.Suspend`/`SuspendMsg` and `ExecProcess`, so a prompt inside the running TUI has a supported path. |
| 9 | OS keychain | **Works.** macOS `/usr/bin/security` round-trips a generic password in ~20 ms; a missing item exits `44` with a clear message. `zalando/go-keyring` on darwin execs exactly that binary (no cgo). `99designs/keyring`'s keychain backend is built `darwin && cgo`. |
| 10 | `${VAR}` expansion semantics | `os.ExpandEnv` silently produces an empty string for unset variables, has no `${VAR:-default}`, and **corrupts a literal `$`** (`p$ssword` becomes `p`). `envsubst` behaves the same minus the `$` case. docker-compose supports defaults, required values, and `$$` escaping, and warns on unset. |
| 11 | Adversarial password round-trip | With URL-escaped input, every tested password (`@ : / % # ? space \` non-ASCII quotes`) survives `url.Parse` → `mysqlURLToNative` → `mysql.ParseDSN` and both pgx URI and keyword forms. A naive unescaped URL fails loudly at parse, so there is no silent misparse. Direct field injection also round-trips exactly. |
| 12 | TLS defaults | pgx defaults to `sslmode=prefer`, which sets `InsecureSkipVerify` and falls back to plaintext (`pgconn/config.go:987`), observed as `server refused TLS connection` followed by a successful plaintext SASL exchange. MySQL defaults to `tls=false`, so plaintext always. The compose Postgres has SSL off, so no TLS path can be tested without a fixture. |

## Credential precedence

First source that yields a value wins. Later sources are not consulted, and the
error message lists the ones that were tried.

| Order | Source | Postgres | MySQL | Per datasource | Notes |
|---|---|---|---|---|---|
| 1 | password in `connection_string` | yes | yes | yes | today's behaviour, unchanged |
| 2 | `password_env` | yes | yes | yes, one variable per entry | no syntax to learn |
| 3 | `password_file` | yes | yes | yes, one file per entry | refused above `0600`; the Docker `_FILE` pattern |
| 4 | vendor ambient | `PGPASSWORD`, `PGPASSFILE`, `~/.pgpass` (pgx, free) | `MYSQL_PWD`, `~/.my.cnf [client]` (datacow reads) | only `~/.pgpass` | compatibility net, not the documented path |
| 5 | `password_keyring` | yes | yes | yes | `<service>/<account>`; a configured miss is an error |
| 6 | `credential_helper` | yes | yes | yes | argv list, secret on stdout |
| 7 | prompt | yes | yes | yes | TTY only, never when stdin is not a terminal |

Only `~/.pgpass` resolves per datasource. `PGPASSWORD`, `MYSQL_PWD`, and
`~/.my.cnf [client]` each hold one credential, so they cover the single-datasource
or single-account case and quietly fail the multi-datasource one. The neutral
sources carry that load, because each is keyed per config entry. Vendor ambient is
there so an existing `psql` or `mysql` habit keeps working, not as the design.

A source configured in the file is authoritative. If it yields nothing, the
connection stops with an error that names the key and the problem. Only the vendor
ambient layer and the prompt are allowed to be absent without complaint.

Setting more than one of `password_env`, `password_keyring`, `credential_helper`
is a config validation error. Ambient resolution still runs underneath, because
that is what the vendors do.

## YAML shape

```yaml
datasources:
  - name: prod
    connection_string: postgres://datacow@db.internal:5432/app

    # exactly one of these, all optional
    password_env: PROD_DB_PASSWORD
    # password_file: ~/.config/datacow/prod.pw
    # password_keyring: datacow/prod
    # credential_helper: ["op", "read", "op://Eng/prod-db/password"]

    tls:
      mode: verify-full            # disable | require | verify-full
      root_cert: ~/certs/prod-ca.pem
      client_cert: ~/certs/client.pem
      client_key: ~/certs/client-key.pem
      server_name: db.internal

    session:
      application_name: datacow
      statement_timeout: 30s
```

| Field | Postgres mapping | MySQL mapping |
|---|---|---|
| `mode: disable` | `sslmode=disable` | `TLS = nil` |
| `mode: require` | `sslmode=require` | `TLS = &tls.Config{InsecureSkipVerify: true}` |
| `mode: verify-full` | `sslmode=verify-full` | `TLS = &tls.Config{RootCAs: pool, ServerName: ...}` |
| `root_cert` | `sslrootcert` | `RootCAs` pool |
| `client_cert` / `client_key` | `sslcert` / `sslkey` | `Certificates` |
| `server_name` | host name | `ServerName` |

`verify-ca` is dropped from the neutral set. Postgres has it natively, MySQL has
no clean equivalent in Go without a custom `VerifyPeerCertificate` callback. Two
modes plus `require` cover every real case.

## Why not a `${VAR}` placeholder syntax

Measured in spike 10. Any whole-string expansion mangles a literal `$` in a
password, and every implementation tested silently substitutes an empty string for
an unset variable. A named `password_env` field has neither failure mode, costs
one map lookup, and reads better in a config file than a DSN full of `${...}`.
Users who need defaults, required-value errors, and `$$` escaping already have
docker-compose for that vocabulary; datacow should not invent a third dialect.

## Rejected options

| Option | Why not |
|---|---|
| Encrypted YAML with a master password | New crypto surface, new recovery failure mode, no OS integration, and the master password lands back in argv or an env var. |
| Keychain as the only store | Headless servers and CI have no unlocked keychain. `security` on a locked keychain is inferred to fail or block; it was not tested. The keychain must be optional and its absence must be a normal "not found". |
| `--password` flag | argv is readable by every local user on this host (spike 7). Same for `--connection-string` with an embedded password. |
| Prompt always | Breaks scripts, and spike 8 shows the prompt fails fast when there is no TTY, which would turn every non-interactive run into a hard failure. |
| `99designs/keyring` | Requires cgo on darwin and carries five backends datacow does not need. `zalando/go-keyring` is three platform files over the same `security` binary measured here. |
| Structured `host:`/`port:`/`user:` schema | Re-encodes vendor-specific options twice and breaks every existing config. The DSN is the vocabulary `psql` and `mysql` already use. |
| Re-emitting a DSN after injecting a password | Unnecessary. Both drivers expose the password field on their parsed config (spike 11). |
| Whole-DSN `${VAR}` expansion | Measured `$` corruption and silent empties (spike 10). |

## Product decisions

### Resolved

1. **Vendor ambient files stay, undocumented.** datacow reads `~/.pgpass`,
   `PGPASSWORD`, `~/.my.cnf`, and `MYSQL_PWD` silently. The README documents only
   the neutral sources, so the per-vendor asymmetry is never taught. The fallback
   exists so an existing `psql` or `mysql` setup keeps working, and the
   "no credential found" error lists it.
2. **`password_file` is a source, and a loose mode is a hard error.** The key points
   at a file holding only the password; a mode looser than `0600` refuses to load
   rather than warning. This is the headless case that needs no keychain session and
   no helper binary.
3. **The prompt is on by default, with `--no-ask`.** When no source yields a value
   and a terminal is attached, datacow asks once, masked. A run without a terminal
   never prompts, it fails fast with the source list.
4. **The keychain is read-only for now.** datacow never writes an item. A
   `--remember` story can add writes later without touching the read path or the
   precedence order.
5. **TLS stays silent on driver defaults.** No startup warning for an unverified or
   plaintext connection. The `tls` block is the only control. Consequence accepted:
   by default a remote Postgres connection may be unverified and a MySQL connection
   is plaintext, because that is what the drivers already do.
6. **A configured source that yields nothing is a hard error.** An unset
   `password_env`, a missing or loose `password_file`, a keychain miss, or a failing
   helper stops the connection with an error naming the key and the problem. Only
   the vendor ambient layer and the prompt are allowed to be absent quietly.
7. **The keychain is best-effort on macOS, Linux, and Windows.** One library covers
   all three. An unavailable backend is reported as unavailable, not as a wrong
   password. Only the macOS path is covered by tests here, and the README says so.
8. **The YAML keys are `password_env`, `password_file`, `password_keyring`, and
   `credential_helper`.** Four flat keys, one of them allowed per datasource. A
   validation error names the two keys that clashed.

### Consequences of the set

A datasource that names a source either gets that credential or fails with a message
about that source. It cannot quietly use a different one. The zero-config path stays
zero-config: a connection string with no password prompts on a terminal, and fails
fast without one. Nothing is written to the keychain or to the config file on the
user's behalf. The config file is authoritative, and the vendor files are a
compatibility net listed second in the error.

# Read-Only Connections for Every Datasource

Datacow is a read-only explorer, but only SQLite enforced that at the database.
Postgres and MySQL sessions were opened read-write, so the guarantee rested on
application code never issuing an INSERT, UPDATE, or DELETE. A bug, a future
editing feature, or a dataset query could write by accident.

Every connection now asks the server for a read-only session, so a write fails
at the database:

| Driver | Session setting |
|---|---|
| SQLite | `PRAGMA query_only = 1` (unchanged) |
| PostgreSQL | `default_transaction_read_only = on` |
| MySQL | `transaction_read_only = ON` |

## Implementation

`db.Connect` applies the setting for every pooled connection. The read-only flag
threads through the driver constructors:

- **PostgreSQL** parses the DSN with `pgx.ParseConfig` and runs
  `SET default_transaction_read_only = on` in an `AfterConnect` hook. Running
  after the startup packet means an `options` value in the DSN or `PGOPTIONS`
  cannot win a race and turn the session writable again.
- **MySQL** parses the DSN with `mysql.ParseDSN`, sets
  `Params["transaction_read_only"] = "ON"`, and opens through
  `mysql.NewConnector`. The driver runs the `SET` on every new connection.
- **SQLite** keeps `query_only(1)` and `busy_timeout(5000)`.

Tests need to create their own tables, so `db.ConnectWritable` opens a session
without the read-only setting. Its doc comment limits it to fixtures;
application code uses `db.Connect`. Only test files call it.

## Tests

`TestPostgres_ReadOnly` and `TestMySQL_ReadOnly` run against the real databases:
`SELECT 1` succeeds, `CREATE TABLE` fails with a read-only error, and no table
is left behind. The `OverridesDSN` variants prove a DSN cannot opt out with
`options=-c default_transaction_read_only=off` or `transaction_read_only=off`.
`TestConnect_SQLiteReadOnly` covers the SQLite path.
`internal/architecture` fails if `ConnectWritable` is referenced outside a test.

Every fixture-writing test now seeds through `ConnectWritable`; conformance,
table stats, schema loading, and export keep read-only clients where the test
does not write.

## Definition of Done

```bash
make fmt-check
go build ./...
make test
make test-race
make lint
make staticcheck
make test-ac
```

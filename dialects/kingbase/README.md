# GORM V1 KingbaseES Dialect

English | [简体中文](README_zh-CN.md)

See the [GORM v1 KingbaseES User Guide (Simplified Chinese)](USER_GUIDE_zh-CN.md) for application setup, compatibility modes, and troubleshooting.

## 1. Scope

This package provides the `kingbase` dialect for GORM V1. During connection initialization, it runs `SHOW database_mode` to select the MySQL or Oracle implementation. A failed query or an unrecognized mode produces a dialect initialization error.

The dialect has been verified with these database releases.

| Mode | Database version |
| --- | --- |
| MySQL | KingbaseES `V009R003C018` |
| Oracle | KingbaseES `V009R002C016` |

## 2. Installation and configuration

`gokb` connects KingbaseES to Go's `database/sql` package. KingbaseES provides the driver, licensing, and technical support.

### 2.1 Obtaining the driver

Download the `gokb` package that matches the target KingbaseES release, client operating system, and compatibility mode. MySQL mode and Oracle mode have separate driver packages. [KingbaseES download center](https://www.kingbase.com.cn/download.html)

### 2.2 Configuring application dependencies

The commands below add two `replace` directives to your application's `go.mod`. Go downloads GORM and the Kingbase dialect from the [`v1.9.16-kingbase` branch](https://github.com/king-db/gorm-v1-kb/tree/v1.9.16-kingbase) and reads the `gokb` driver from a local directory.

Run these Bash commands in an empty directory. Skip `go mod init` for an existing module. Replace `/opt/kingbase/gokb` with the directory containing the driver's `go.mod`. On Windows, use a path such as `D:/KingbaseES/gokb`.

```bash
go mod init example.com/kingbase-demo
go mod edit -require=github.com/jinzhu/gorm@v1.9.16
go mod edit -replace=kingbase.com/gokb=/opt/kingbase/gokb
rev=$(git ls-remote --exit-code https://github.com/king-db/gorm-v1-kb.git refs/heads/v1.9.16-kingbase | cut -f1)
test -n "$rev" && go mod edit -replace=github.com/jinzhu/gorm=github.com/king-db/gorm-v1-kb@"$rev"
```

The commands use the latest commit on `v1.9.16-kingbase`. After saving `main.go` below, run `go mod tidy` to record the resolved version in your application’s `go.mod`.

### 2.3 Registering the driver

Use the blank import `_ "kingbase.com/gokb"` in your application so the driver registers with `database/sql`. Check this import if opening a connection returns `sql: unknown driver "kingbase"`.

Importing the Kingbase dialect package registers the dialect and its callbacks. `kingbase.Register()` remains available for existing callers, and registration runs only once.

## 3. Usage

### 3.1 Opening a connection

Save the following program as `main.go`. Replace the example connection details with those for your instance. The MySQL R3 driver uses `get_last_insert_id=yes` for primary key backfill. For Oracle R2, use the matching driver and omit that option.

```go
package main

import (
	"log"

	"github.com/jinzhu/gorm/dialects/kingbase"
	_ "kingbase.com/gokb"
)

func main() {
	dsn := "host=127.0.0.1 port=54321 user=demo password=demo_password dbname=demo sslmode=disable get_last_insert_id=yes"
	db, err := kingbase.Open(dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	log.Printf("dialect=%s", db.Dialect().GetName())
}
```

Run the program in the application directory.

```bash
go mod tidy
go run .
```

A successful connection prints `dialect=kingbase-mysql` or `dialect=kingbase-oracle`. The example uses `sslmode=disable` for local testing. Configure TLS for your deployment. To read the DSN from the environment, import `os` and use `dsn := os.Getenv("KINGBASE_DSN")`.

`kingbase.Open` accepts a DSN, a driver name and DSN, or an existing connection that implements `gorm.SQLCommon`. It rejects nil connection pointers before initialization. If the `database_mode` query fails or returns an unsupported mode, `Open` returns the initialization error and closes only a pool it created for that call. The caller remains responsible for any connection it supplied. After a successful open, `db.Close()` still closes the underlying pool according to GORM V1's behavior.

Existing applications can also call `gorm.Open("kingbase", ...)`. Check the error from `gorm.Open` first, then check the dialect initialization result. If you pass a `*sql.DB`, use a non-nil pool because GORM V1 calls `Ping()` after initializing the dialect.

```go
db, err := gorm.Open("kingbase", dsn)
if err != nil {
	return err
}

type dialectInitializer interface {
	DialectInitializationError() error
}

if initializer, ok := db.Dialect().(dialectInitializer); ok {
	if err := initializer.DialectInitializationError(); err != nil {
		_ = db.Close()
		return err
	}
}
```

### 3.2 Configuring the connection pool

Use `db.DB()` when the handle is backed by a `*sql.DB`. You can also use `kingbase.SQLDB(db)`, which returns an error for handles without a pool, such as active transactions.

```go
pool, err := kingbase.SQLDB(db)
if err != nil {
	return err
}
pool.SetMaxOpenConns(20)
```

### 3.3 Migrating table schemas

Use `kingbase.AutoMigrate` for automatic schema migration. GORM V1's `HasTable`, `HasColumn`, and `HasIndex` return only a boolean. If a metadata query fails, the Kingbase migration entry point blocks subsequent DDL from that call and returns the first original query error. Application writes and other migrations on the same pool run independently.

```go
if err := kingbase.AutoMigrate(db.Table("accounts"), &Account{}); err != nil {
	return err
}
```

Native `db.AutoMigrate(...)` uses GORM V1's boolean checks. If you previously called `kingbase.MetadataError(db)` to get migration errors, check the error returned by `kingbase.AutoMigrate`.

Migration uses a separate GORM session with the table name resolved from the caller's session, its `gorm:table_options`, and GORM's default SQL logging. If you pass a transaction, the migration uses that transaction for metadata queries and DDL. The caller controls commit and rollback.

For unnamed `index` and `unique_index` tags, Kingbase adds a stable suffix based on the original table and column names when GORM V1's naming rule would lose information such as non-ASCII characters or hyphens. Ordinary ASCII names retain GORM V1's naming. Explicit tags that share a name still create a composite index.

If an earlier version merged columns that should be independently unique into one composite index, check for duplicate data before migrating the indexes. `AutoMigrate` can add separate indexes. Handle the old composite index in a separate migration.

### 3.4 Removing an index

Use `kingbase.RemoveIndex` and check its return value. GORM V1's `db.RemoveIndex(...)` discards errors returned by the dialect during index removal.

```go
if err := kingbase.RemoveIndex(db.Table("app.accounts"), "idx_accounts_email"); err != nil {
	return err
}
```

The function checks that the index belongs to the specified table. If the table name has no schema qualifier, it looks in the current schema. It returns an error for a missing index, a mismatched table, or conflicting schema qualifiers. Driver errors from the catalog lookup or deletion are returned directly. Run migrations sequentially if they replace an index with the same name.

## 4. MySQL R3 compatibility mode

### 4.1 Supported features

- Backtick quoting and escaping, `?` parameter binding, and schema-qualified object names.
- Native R3 unsigned integer types from `TINYINT UNSIGNED` through `BIGINT UNSIGNED`, and native `AUTO_INCREMENT` definitions.
- Table, column, index, and foreign key checks through `information_schema` and `pg_indexes`. `ModifyColumn` generates `ALTER TABLE ... MODIFY COLUMN ...`, and `RemoveIndex` generates `DROP INDEX index_name`.
- Prefix indexes, special index names, and schema-qualified indexes. Generated index and constraint names are shortened according to the instance's `max_identifier_length`.
- Pagination with `LIMIT`, `OFFSET`, or an offset alone. `Group`, `Having`, and `Count` can be combined with soft-delete filters.

### 4.2 Usage

Set `get_last_insert_id=yes` in the DSN. Ordinary `Create` uses the ID returned by `gokb`. The driver may return `0` when the auto-increment column is not the first column in the table. For a key that was blank before the insert, the dialect checks the actual column definition and reads `last_insert_id()` in the same transaction for an `AUTO_INCREMENT` column. This covers initially nil pointer keys. Explicit pointer keys follow GORM V1's normal insert behavior.

Set `gorm:insert_modifier` to `IGNORE` to use `INSERT IGNORE`.

```go
if err := db.Set("gorm:insert_modifier", "IGNORE").Create(&account).Error; err != nil {
	return err
}
```

The matching `gokb` driver cannot return generated IDs for `INSERT IGNORE` through `Result.LastInsertId()`, so the dialect handles primary key backfill separately. After a successful insert, it checks the actual column definition and reads `last_insert_id()` only for a previously blank integer primary key on an `AUTO_INCREMENT` column. Database defaults on non-auto-increment columns still apply. When a duplicate causes the insert to be skipped, `RowsAffected` is `0`.

With `AUTO_INCREMENT:false`, the dialect skips session ID backfill. If the insert omits the key column, the database applies its default when one is defined. Transactions, hooks, association saves, default handling, and SQL tracing follow GORM V1's usual flow.

### 4.3 Known limitations

- `LastInsertId()` returns `int64`, so the highest `uint64` value that can be backfilled for an auto-increment key is `MaxInt64`. A non-auto-increment `BIGINT UNSIGNED` can use the native R3 unsigned range.
- R3 may reject `ENUM` members that differ only in letter case.
- If a non-primary `AUTO_INCREMENT` column needs a separately created index, table creation can fail because GORM V1 creates the table before the index.
- When using `db.Exec`, write `DROP INDEX ... ON table_name`, `DROP CHECK`, and `DROP FOREIGN KEY` statements using the syntax accepted by the target R3 instance.

## 5. Oracle R2 compatibility mode

### 5.1 Supported features

- Double-quoted identifiers and escaping, numbered parameters such as `:1`, and schema-qualified object names.
- Types such as `NUMBER` and `TIMESTAMP`, and `IDENTITY` columns for generated keys. Strings with a declared length within the supported range use `VARCHAR2`. Strings without a length or above that range use `TEXT`.
- `BYTEA` for ordinary byte data, `UUID` for UUID/GUID values, and `JSONB` for `json.RawMessage`. Use `CLOB` or `BLOB` by specifying the column type explicitly.
- Table, column, index, and foreign key checks through `information_schema` and `pg_indexes`. `ModifyColumn` generates `ALTER TABLE ... MODIFY ...`.
- Pagination with `FETCH FIRST` and `OFFSET ... FETCH NEXT`, `DUAL`, and primary key backfill through `RETURNING`.

### 5.2 Usage

Use `NewOracleMigrator` to migrate column comments in Oracle mode.

```go
if err := kingbase.NewOracleMigrator(db).AutoMigrate(&Account{}).Error; err != nil {
	return err
}
```

When `kingbase.AutoMigrate` or `NewOracleMigrator` creates tables and columns, it uses model associations to match `uint64` foreign keys and many-to-many join columns with the base types of their referenced `uint64` columns. The identity property stays on the referenced column. If the association is ambiguous or the actual column type differs from the model, specify the foreign key type with a `type` tag or define a custom join table. Change existing column types in a separate migration.

In Oracle mode, automatic migration double-quotes names from `index` and `unique_index` tags and preserves their case. If a dot is part of the index name, enclose the whole name in double quotes in the tag value. Specify the schema on the table, as in `db.Table("app.orders")`, and put the index name alone in the tag.

When calling native `AddIndex` or `AddUniqueIndex` directly, include double quotes in the argument for index names containing special characters or reserved words, or when case matters.

```go
if err := db.Table("app.orders").AddIndex(`"idx-order"`, "name").Error; err != nil {
	return err
}
```

Review and migrate existing indexes whose names were folded to lowercase by an earlier version.

### 5.3 Known limitations

- Auto-increment `uint64` keys use native `BIGINT IDENTITY`. Its sequence is signed and generates values up to `MaxInt64`. A non-auto-increment `NUMBER(20)` field can store the full `uint64` range.
- GORM V1's automatic migration uses `HasIndex` to check whether an index exists. It does not read back or verify an index definition after creation.

## 6. Shared behavior and limitations

- `db.Exec` passes raw SQL to the driver. Use the syntax for the target instance's compatibility mode.
- GORM V1's dialect interface has no CHECK-constraint migration method. To manage CHECK constraints, execute SQL supported by the target instance.
- `kingbase.AutoMigrate` executes DDL one statement at a time. When migrating through a pool, DDL executed successfully before a failure may remain in effect.
- Hooks and association saves follow the GORM V1 callback order.

## 7. Testing

### 7.1 Configuring test dependencies

Run these commands from the root of a dedicated GORM test checkout. Replace `/opt/kingbase/gokb` with the directory containing the matching driver’s `go.mod`.

```bash
cd /path/to/gorm-v1-kb
go mod edit -replace=kingbase.com/gokb=/opt/kingbase/gokb
go mod tidy
```

These commands update the repository’s existing `go.mod` and `go.sum`. The `go mod tidy` command resolves the driver and test dependencies, including `civil`, `decimal`, and `go-sqlmock`. To switch modes, run `go mod edit` with the matching driver path, then run `go mod tidy` again. Keep the local driver path and test dependency changes out of the patch you submit.

### 7.2 Static checks and unit tests

```bash
go vet ./dialects/kingbase
go test -tags=kingbase_test -mod=readonly \
  ./dialects/kingbase/test/unit ./dialects/kingbase/test/testutil
go test -tags=kingbase_test -mod=readonly -race \
  ./dialects/kingbase/test/unit
go vet -tags=kingbase_test -mod=readonly \
  ./dialects/kingbase/...
```

### 7.3 MySQL R3 integration tests

Complete section 7.1 with the MySQL R3 driver. Use a dedicated test database and replace the example DSN with your test configuration. Set `REQUIRE_KINGBASE_DB=1` so a connection failure is reported as a test failure. If the MySQL DSN omits `get_last_insert_id`, the test helper adds `yes`.

```bash
export KINGBASE_MYSQL_DSN='host=127.0.0.1 port=54331 user=system password=*** dbname=test sslmode=disable get_last_insert_id=yes'
export REQUIRE_KINGBASE_DB=1

go test -tags=kingbase_test -mod=readonly -v -count=1 \
  ./dialects/kingbase/test/integration \
  -run '^TestKingbaseMySQLMode_FullIntegration$'

go test -tags=kingbase_test -mod=readonly -v -count=1 \
  ./dialects/kingbase/test/integration \
  -run '^TestKingbaseMySQLMode_NormalCreateNonFirstPrimaryKey$'

go test -tags=kingbase_test -mod=readonly -v -count=1 \
  ./dialects/kingbase/test/integration \
  -run '^TestKingbaseMySQLMode_InsertIgnoreAdapter'
```

Use the same configuration to verify the public `kingbase.Open` entry point. The three tests cover mode detection, writes and pool closure, explicit transaction rollback, and successful writes and migrations after a migration failure. Confirm that all three subtests pass with zero skips.

```bash
go test -tags=kingbase_test -mod=readonly -v -count=1 \
  ./dialects/kingbase/test/integration \
  -run '^TestKingbase(PublicOpenSessionLifecycle|TransactionDDLUsesCurrentConnection|AutoMigrateMetadataErrorIsIsolated)$/^mysql$'
```

### 7.4 Oracle R2 integration tests

Repeat section 7.1 with the Oracle R2 driver. Use a dedicated test database and replace the example DSN with your test configuration.

```bash
export KINGBASE_ORACLE_DSN='host=127.0.0.1 port=54332 user=system password=*** dbname=test sslmode=disable'
export REQUIRE_KINGBASE_DB=1

go test -tags=kingbase_test -mod=readonly -v -count=1 \
  ./dialects/kingbase/test/integration \
  -run '^TestKingbaseOracle'
```

Run the same `kingbase.Open` acceptance tests with the Oracle configuration. Confirm that all three subtests pass with zero skips.

```bash
go test -tags=kingbase_test -mod=readonly -v -count=1 \
  ./dialects/kingbase/test/integration \
  -run '^TestKingbase(PublicOpenSessionLifecycle|TransactionDDLUsesCurrentConnection|AutoMigrateMetadataErrorIsIsolated)$/^oracle$'
```

## 8. Directory layout

```text
dialects/
└── kingbase/                 # KingbaseES dialect implementation
    ├── README.md              # English usage and verification guide
    ├── README_zh-CN.md        # Chinese usage and verification guide
    └── test/
        ├── unit/              # SQL mock and public API tests
        ├── integration/       # Real-database functional acceptance tests
        ├── regression/        # GORM V1 behavior regression tests
        ├── negative/          # Error propagation and failure scenarios
        ├── nonfunctional/     # Concurrency, performance, and resilience
        └── testutil/          # Shared connections, logging, and helpers
```

Key implementation files

| File | Responsibility |
| --- | --- |
| `dialect.go` | Dialect registration, connection entry point, and compatibility mode detection |
| `dialect_mysql.go` | MySQL-mode `Dialect` methods, pagination, DDL, and generated names |
| `dialect_mysql_types.go` | GORM MySQL type reuse while retaining native R3 definitions |
| `dialect_mysql_metadata.go` | MySQL-mode metadata queries |
| `dialect_mysql_callbacks.go` | Ordinary Create ID fallback and `INSERT IGNORE` handling |
| `dialect_callbacks.go` | Grouped-count handling shared by both modes |
| `dialect_oracle.go` | Oracle-mode dialect interface, types, pagination, and DDL |
| `dialect_oracle_metadata.go` | Oracle-mode metadata queries |
| `metadata.go` | Migration metadata error tracking and underlying connection pool access |
| `migration.go` | Shared automatic migration entry point and separate migration sessions |
| `index.go` | Index removal, ownership checks, and error propagation |
| `index_names.go` | Automatic index naming shared by both modes |
| `oracle_bind.go` | Oracle `:name` bind creation and name validation |
| `oracle_migration.go` | Oracle-specific migration entry point |
| `oracle_migration_keys.go` | Oracle `uint64` association column types during migration |

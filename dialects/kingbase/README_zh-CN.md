# GORM V1 KingbaseES 适配说明

[English](README.md) | 简体中文

应用接入、兼容模式和故障排查见 [GORM v1 KingbaseES 用户手册](USER_GUIDE_zh-CN.md)。

## 1. 适用范围

本项目为 GORM V1 提供 KingbaseES 方言。应用统一使用 `kingbase` 方言名。初始化连接时，方言通过 `SHOW database_mode` 识别兼容模式，并选择相应的 MySQL 或 Oracle 实现。查询失败或返回未知值时，方言会记录初始化错误。

已验证的数据库版本如下。

| 模式 | 数据库版本 |
| --- | --- |
| MySQL | KingbaseES `V009R003C018` |
| Oracle | KingbaseES `V009R002C016` |

## 2. 安装与配置

`gokb` 是 KingbaseES 的 Go 数据库驱动，可通过标准库 `database/sql` 使用。驱动的授权、分发和技术支持由电科金仓提供。

### 2.1 获取驱动

请下载与目标 KingbaseES 版本、客户端操作系统及兼容模式匹配的 `gokb` 驱动。MySQL 和 Oracle 模式各自使用配套的驱动包。[电科金仓官网下载中心](https://www.kingbase.com.cn/download.html)

### 2.2 配置应用依赖

以下命令会在应用的 `go.mod` 中添加两条 `replace`，让 Go 从金仓维护的 [`v1.9.16-kingbase` 分支](https://github.com/king-db/gorm-v1-kb/tree/v1.9.16-kingbase) 下载包含 Kingbase 方言的 GORM 源码，并从本地目录读取 `gokb` 驱动。

在空目录中执行以下 Bash 命令。已有 Go 模块可跳过 `go mod init`。将 `/opt/kingbase/gokb` 换成驱动的 `go.mod` 所在目录。Windows 路径可写成 `D:/KingbaseES/gokb`。

```bash
go mod init example.com/kingbase-demo
go mod edit -require=github.com/jinzhu/gorm@v1.9.16
go mod edit -replace=kingbase.com/gokb=/opt/kingbase/gokb
rev=$(git ls-remote --exit-code https://github.com/king-db/gorm-v1-kb.git refs/heads/v1.9.16-kingbase | cut -f1)
test -n "$rev" && go mod edit -replace=github.com/jinzhu/gorm=github.com/king-db/gorm-v1-kb@"$rev"
```

上述命令通过 `rev` 指定 `v1.9.16-kingbase` 分支的最新提交。保存第 3.1 节的 `main.go` 后，运行 `go mod tidy` 将对应版本写入应用的 `go.mod`。

### 2.3 注册驱动

在应用中用 `_ "kingbase.com/gokb"` 导入驱动，由驱动向 `database/sql` 注册。遇到 `sql: unknown driver "kingbase"` 时，请先检查这条导入是否存在。

Kingbase 方言及其回调在导入方言包时注册。`kingbase.Register()` 保留供已有代码调用，注册只执行一次。

## 3. 使用方式

### 3.1 建立连接

将下列程序保存为 `main.go`，把 DSN 中的地址、端口、账号、密码和库名改为实际值。MySQL R3 使用 `get_last_insert_id=yes` 回填自增主键。连接 Oracle R2 时，使用对应的驱动并去掉该参数。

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

在应用目录中执行以下命令。

```bash
go mod tidy
go run .
```

连接成功后，程序会输出 `dialect=kingbase-mysql` 或 `dialect=kingbase-oracle`。示例中的 `sslmode=disable` 用于本机测试，部署时请按实例要求配置 TLS。也可以将连接串写入环境变量 `KINGBASE_DSN`，在程序中导入 `os`，用 `dsn := os.Getenv("KINGBASE_DSN")` 读取。

`kingbase.Open` 可直接接收 DSN，也可接收驱动名和 DSN，或实现 `gorm.SQLCommon` 的已有连接。空连接指针会在初始化前被拒绝。查询 `database_mode` 失败或返回不支持的模式时，`kingbase.Open` 会返回初始化错误，只清理本次调用创建的连接池。调用方传入的连接仍由调用方管理。打开成功后，`db.Close()` 仍按 GORM V1 的语义关闭底层连接池。

已有应用可继续使用 `gorm.Open("kingbase", ...)`。使用该入口时，应先检查打开连接的返回值，再读取方言初始化结果。若传入 `*sql.DB`，请确认连接池指针非空，因为 GORM V1 会在初始化方言后调用 `Ping()`。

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

### 3.2 配置连接池

底层连接是 `*sql.DB` 时，可通过 `db.DB()` 获取连接池。也可使用 `kingbase.SQLDB(db)`。传入事务句柄等无法取得连接池的句柄时，该函数会返回错误。

```go
pool, err := kingbase.SQLDB(db)
if err != nil {
	return err
}
pool.SetMaxOpenConns(20)
```

### 3.3 迁移表结构

使用 `kingbase.AutoMigrate` 执行自动迁移。GORM V1 的 `HasTable`、`HasColumn` 和 `HasIndex` 只能返回布尔值。元数据查询失败时，Kingbase 迁移入口会拦截本次迁移随后生成的 DDL，并返回首个原始查询错误。同一连接池上的业务写入和其他迁移各自独立执行。

```go
if err := kingbase.AutoMigrate(db.Table("accounts"), &Account{}); err != nil {
	return err
}
```

原生 `db.AutoMigrate(...)` 沿用 GORM V1 的布尔判断。原来通过 `kingbase.MetadataError(db)` 读取迁移错误的调用方，改为检查 `kingbase.AutoMigrate` 的返回值。

迁移使用独立的 GORM 会话，按原会话的规则解析表名，沿用 `gorm:table_options`，并使用 GORM 默认 SQL 日志配置。传入事务句柄时，查询和 DDL 都在该事务中执行，提交和回滚由调用方负责。

使用无名称的 `index` 或 `unique_index` 标签时，如果默认命名会丢失中文、连字符等信息，Kingbase 会根据原始表名和列名追加稳定后缀。常规 ASCII 索引名沿用 GORM V1 的命名。同名的显式标签仍用于创建联合索引。

如果旧版本已将应独立唯一的列合并到一个联合索引，请先检查重复数据，再单独迁移索引。`AutoMigrate` 可以新增独立索引，已有的联合索引需另行处理。

### 3.4 删除索引

使用 `kingbase.RemoveIndex` 删除索引并检查返回的错误。原生 `db.RemoveIndex(...)` 会丢弃方言返回的删除错误。

```go
if err := kingbase.RemoveIndex(db.Table("app.accounts"), "idx_accounts_email"); err != nil {
	return err
}
```

新入口会先检查索引是否属于指定表。表名未限定 schema 时，在当前 schema 中查找。索引缺失、归属不符或显式 schema 冲突时，入口会返回错误。查询和删除产生的驱动错误会原样返回。若同时有其他迁移重建同名索引，应将这些 DDL 串行执行。

## 4. MySQL R3 兼容模式

### 4.1 支持范围

- 支持反引号引用和转义、`?` 参数绑定以及带 schema 的对象名。
- 使用 R3 原生的无符号整数类型，包括 `TINYINT`、`SMALLINT`、`MEDIUMINT`、`INT` 和 `BIGINT` 的 `UNSIGNED` 形式。自增列使用 `AUTO_INCREMENT`。
- 通过 `information_schema` 和 `pg_indexes` 查询表、列、索引和外键。`ModifyColumn` 生成 `ALTER TABLE ... MODIFY COLUMN ...`，`RemoveIndex` 生成 `DROP INDEX 索引名`。
- 支持前缀索引、特殊索引名和带 schema 的索引名。自动生成的索引名和约束名按实例的 `max_identifier_length` 缩短。
- 支持 `LIMIT`、`OFFSET`、只指定 `OFFSET` 的分页，以及 `Group`、`Having`、`Count` 与软删除条件的组合查询。

### 4.2 使用说明

连接时在 DSN 中设置 `get_last_insert_id=yes`。普通 `Create` 优先使用 `gokb` 返回的主键。自增主键列不在首位时，驱动可能返回 `0`。如果主键原来为空，方言会核对实际列定义，并在同一事务中为 `AUTO_INCREMENT` 列读取 `last_insert_id()`。这也适用于原来为 `nil` 的指针主键。显式传入的指针主键沿用 GORM V1 的插入行为。

使用 `INSERT IGNORE` 时，通过 `gorm:insert_modifier` 指定 `IGNORE`。

```go
if err := db.Set("gorm:insert_modifier", "IGNORE").Create(&account).Error; err != nil {
	return err
}
```

配套 `gokb` 无法通过 `Result.LastInsertId()` 取得 `INSERT IGNORE` 的自增值，因此方言在成功插入后核对实际列定义，只为原本为空且数据库列确为 `AUTO_INCREMENT` 的整数主键读取 `last_insert_id()`。非自增列的数据库默认值照常写入。命中重复键而跳过插入时，`RowsAffected` 为 `0`。

标记为 `AUTO_INCREMENT:false` 的主键会跳过会话 ID 回填。如果插入语句省略了这一列，数据库会使用表中为该列配置的默认值。事务、Hook、关联保存、默认值处理和 SQL 跟踪沿用 GORM V1 的处理流程。

### 4.3 已知限制

- `LastInsertId()` 返回 `int64`，因此 `uint64` 自增主键的回填上限为 `MaxInt64`。非自增 `BIGINT UNSIGNED` 可读写 R3 原生支持的无符号整数范围。
- R3 的 `ENUM` 可能拒绝仅大小写不同的成员。
- 如果非主键 `AUTO_INCREMENT` 列依赖另建索引，GORM V1 先建表再建索引的顺序可能导致建表失败。
- 使用 `db.Exec` 时，`DROP INDEX ... ON 表名`、`DROP CHECK` 和 `DROP FOREIGN KEY` 等语句需要按目标 R3 实例支持的语法编写。

## 5. Oracle R2 兼容模式

### 5.1 支持范围

- 支持双引号引用和转义、`:1` 等编号参数以及带 schema 的对象名。
- 支持 `NUMBER`、`TIMESTAMP` 等类型以及 `IDENTITY` 自增列。指定长度且在支持范围内的字符串使用 `VARCHAR2`，未指定长度或超出范围时使用 `TEXT`。
- 普通字节数据使用 `BYTEA`，UUID/GUID 和 `json.RawMessage` 分别使用 `UUID` 和 `JSONB`。显式指定字段类型时可使用 `CLOB` 或 `BLOB`。
- 通过 `information_schema` 和 `pg_indexes` 查询表、列、索引和外键。`ModifyColumn` 生成 `ALTER TABLE ... MODIFY ...`。
- 支持 `FETCH FIRST` 和 `OFFSET ... FETCH NEXT` 分页、`DUAL` 以及使用 `RETURNING` 回填主键。

### 5.2 使用说明

需要迁移字段注释时，使用 Oracle 模式的 `NewOracleMigrator`。

```go
if err := kingbase.NewOracleMigrator(db).AutoMigrate(&Account{}).Error; err != nil {
	return err
}
```

使用 `kingbase.AutoMigrate` 或 `NewOracleMigrator` 新建表和列时，适配层会根据模型关联，让 `uint64` 外键和多对多中间表列沿用被引用 `uint64` 列的基类型。自增属性留在被引用列上。若模型关联不明确，或实际列类型与模型定义不同，可用 `type` 标签指定普通外键列的类型，或定义自定义中间表。已有列类型需单独迁移。

Oracle 模式自动迁移时会为 `index` 和 `unique_index` 标签中的索引名加双引号，保留原有大小写。索引名本身含点时，请在标签值中用双引号包住整个名称。创建索引时通过 `db.Table("app.orders")` 指定表所在的 schema，标签只填写索引名。

直接调用原生 `AddIndex` 或 `AddUniqueIndex` 时，含特殊字符、保留字或需保留大小写的索引名应在参数中携带双引号。

```go
if err := db.Table("app.orders").AddIndex(`"idx-order"`, "name").Error; err != nil {
	return err
}
```

旧版创建时已折叠为小写的索引需单独核对和迁移。

### 5.3 已知限制

- 自增 `uint64` 主键使用原生 `BIGINT IDENTITY`。其序列是有符号的，生成值上限为 `MaxInt64`。非自增字段可通过 `NUMBER(20)` 读写完整的 `uint64` 范围。
- GORM V1 的自动迁移通过 `HasIndex` 判断索引是否存在，创建索引后不回查或校验索引定义。

## 6. 通用行为与限制

- `db.Exec` 会将原始 SQL 交给驱动执行。请按目标实例的兼容模式编写 SQL。
- GORM V1 的方言接口没有 CHECK 约束迁移方法。如需管理 CHECK 约束，可执行目标实例支持的原始 SQL。
- `kingbase.AutoMigrate` 逐条执行 DDL。通过普通连接池执行迁移时，出错前已完成的 DDL 可能保留。
- Hook 和关联保存沿用 GORM V1 的回调顺序。

## 7. 测试

### 7.1 配置测试依赖

在 GORM 源码仓库根目录执行以下命令。将 `/opt/kingbase/gokb` 换成目标兼容模式配套驱动的 `go.mod` 所在目录。

```bash
cd /path/to/gorm-v1-kb
go mod edit -replace=kingbase.com/gokb=/opt/kingbase/gokb
go mod tidy
```

上述命令直接更新仓库根目录的 `go.mod` 和 `go.sum`。`go mod tidy` 会自动解析驱动和测试所需的依赖，包括 `civil`、`decimal` 和 `go-sqlmock`。切换兼容模式时，换用对应的驱动路径，重新执行 `go mod edit` 和 `go mod tidy`。建议使用独立的测试工作副本，提交代码时排除本机驱动路径和测试产生的依赖变更。

### 7.2 静态检查与单元测试

```bash
go vet ./dialects/kingbase
go test -tags=kingbase_test -mod=readonly \
  ./dialects/kingbase/test/unit ./dialects/kingbase/test/testutil
go test -tags=kingbase_test -mod=readonly -race \
  ./dialects/kingbase/test/unit
go vet -tags=kingbase_test -mod=readonly \
  ./dialects/kingbase/...
```

### 7.3 MySQL R3 集成测试

按第 7.1 节配置 MySQL R3 驱动。请使用专用测试库，并将示例 DSN 替换为实际配置。设置 `REQUIRE_KINGBASE_DB=1` 后，连接失败会让测试报错。MySQL DSN 未指定 `get_last_insert_id` 时，测试入口会补上 `yes`。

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

用同一套配置验收公开入口 `kingbase.Open`。下列三项用例覆盖模式识别、写入与连接池关闭、显式事务回滚，以及迁移失败后独立写入和再次迁移。验收时确认三个子用例均通过且没有跳过。

```bash
go test -tags=kingbase_test -mod=readonly -v -count=1 \
  ./dialects/kingbase/test/integration \
  -run '^TestKingbase(PublicOpenSessionLifecycle|TransactionDDLUsesCurrentConnection|AutoMigrateMetadataErrorIsIsolated)$/^mysql$'
```

### 7.4 Oracle R2 集成测试

按第 7.1 节切换到 Oracle R2 驱动。请使用专用测试库，并将示例 DSN 替换为实际配置。

```bash
export KINGBASE_ORACLE_DSN='host=127.0.0.1 port=54332 user=system password=*** dbname=test sslmode=disable'
export REQUIRE_KINGBASE_DB=1

go test -tags=kingbase_test -mod=readonly -v -count=1 \
  ./dialects/kingbase/test/integration \
  -run '^TestKingbaseOracle'
```

用 Oracle 配置运行同一组 `kingbase.Open` 验收用例。确认三个子用例均通过且没有跳过。

```bash
go test -tags=kingbase_test -mod=readonly -v -count=1 \
  ./dialects/kingbase/test/integration \
  -run '^TestKingbase(PublicOpenSessionLifecycle|TransactionDDLUsesCurrentConnection|AutoMigrateMetadataErrorIsIsolated)$/^oracle$'
```

## 8. 目录结构

```text
dialects/
└── kingbase/              # KingbaseES 方言实现
    ├── README.md           # 英文使用、验证与目录说明
    ├── README_zh-CN.md     # 中文使用、验证与目录说明
    └── test/
        ├── unit/            # SQL Mock 与公开接口测试
        ├── integration/     # 真实数据库功能与适配验收
        ├── regression/      # GORM V1 行为回归
        ├── negative/        # 错误传播与异常场景
        ├── nonfunctional/   # 并发、性能和稳定性
        └── testutil/        # 测试连接、日志和公共辅助
```

主要实现文件如下。

| 文件 | 职责 |
| --- | --- |
| `dialect.go` | 方言注册、连接入口和兼容模式识别 |
| `dialect_mysql.go` | MySQL `Dialect` 方法、分页、DDL 和自动名称 |
| `dialect_mysql_types.go` | 复用 GORM MySQL 类型并保留 R3 原生定义 |
| `dialect_mysql_metadata.go` | MySQL 模式元数据查询 |
| `dialect_mysql_callbacks.go` | 普通 Create 主键兜底及 `INSERT IGNORE` |
| `dialect_callbacks.go` | 两个模式共用的分组计数修补 |
| `dialect_oracle.go` | Oracle 方言接口、类型、分页和 DDL |
| `dialect_oracle_metadata.go` | Oracle 模式元数据查询 |
| `metadata.go` | 迁移元数据错误跟踪、获取底层连接池 |
| `migration.go` | 通用自动迁移入口和独立迁移会话 |
| `index.go` | 删除索引入口、索引归属校验和错误传递 |
| `index_names.go` | 两种模式共用的匿名索引命名 |
| `oracle_bind.go` | Oracle `:name` 命名绑定变量构造与名称校验 |
| `oracle_migration.go` | Oracle 专项迁移入口 |
| `oracle_migration_keys.go` | Oracle 迁移中的 `uint64` 关联列类型推导 |

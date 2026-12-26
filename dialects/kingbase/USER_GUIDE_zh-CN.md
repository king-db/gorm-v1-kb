# GORM v1 KingbaseES 用户手册

本手册面向使用 GORM v1 接入 KingbaseES 的 Go 应用开发者。首次接入可按[快速开始](#2-快速开始)完成连接、建表和读写。已有 GORM v1 应用可直接查看[迁移与排错](#6-迁移与排错)。

## 1. 适用范围

调用 `kingbase.Open` 时，方言通过 `SHOW database_mode` 读取目标实例的兼容模式，据此选择 SQL 语法和类型映射。

| 已验证的兼容模式 | KingbaseES 服务端版本 | Go 驱动 |
| --- | --- | --- |
| MySQL R3 | `V009R003C018` | 与该 MySQL 版本配套的 `gokb` |
| Oracle R2 | `V009R002C016` | 与该 Oracle 版本配套的 `gokb` |

项目在 Go 1.22.5 下验证了本手册的快速开始示例。使用其他数据库或驱动版本时，请在目标环境复核连接、主键回填和自动迁移等行为。

## 2. 快速开始

### 2.1 配置应用依赖

准备一套可连接的 KingbaseES 测试库，账号需能在当前 schema 中建表、插入和查询。解压与服务端版本、兼容模式及客户端平台匹配的 `gokb`。驱动获取和模块配置见[金仓下载中心](https://www.kingbase.com.cn/download.html)和[金仓 Gokb 指南](https://help.kingbase.com.cn/v9.3.11/development/client-interfaces/go/go-1.html)。

以下命令会在应用的 `go.mod` 中添加两条 `replace`，让 Go 从金仓维护的 [`v1.9.16-kingbase` 分支](https://github.com/king-db/gorm-v1-kb/tree/v1.9.16-kingbase) 下载包含 Kingbase 方言的 GORM 源码，并从本地目录读取 `gokb` 驱动。

在空目录中执行以下 Bash 命令。已有 Go 模块可跳过 `go mod init`。将 `/opt/kingbase/gokb` 换成驱动的 `go.mod` 所在目录。Windows 路径可写成 `D:/KingbaseES/gokb`。

```bash
go mod init example.com/kingbase-demo
go mod edit -require=github.com/jinzhu/gorm@v1.9.16
go mod edit -replace=kingbase.com/gokb=/opt/kingbase/gokb
rev=$(git ls-remote --exit-code https://github.com/king-db/gorm-v1-kb.git refs/heads/v1.9.16-kingbase | cut -f1)
test -n "$rev" && go mod edit -replace=github.com/jinzhu/gorm=github.com/king-db/gorm-v1-kb@"$rev"
```

上述命令通过 `rev` 指定 `v1.9.16-kingbase` 分支的最新提交。保存第 2.3 节的 `main.go` 后，运行 `go mod tidy` 将对应版本写入应用的 `go.mod`。

### 2.2 配置连接串

按目标实例选择一条连接串，替换地址、端口、账号、密码和数据库名。将完整连接串填入下方程序的 `dsn` 变量。下面的 `sslmode=disable` 用于本机测试。部署时按目标实例要求配置 TLS，参数见[金仓连接管理指南](https://help.kingbase.com.cn/v9/development/client-interfaces/go/go-2.html)。

**MySQL R3**

```text
host=127.0.0.1 port=54321 user=demo password=demo_password dbname=demo sslmode=disable get_last_insert_id=yes
```

**Oracle R2**

```text
host=127.0.0.1 port=54321 user=demo password=demo_password dbname=demo sslmode=disable
```

### 2.3 运行示例

将下列程序保存为 `main.go`。程序在显式事务中创建一个带时间后缀的示例表，插入并查询一条记录，退出时回滚表和记录。

```go
package main

import (
	"fmt"
	"log"
	"time"

	"github.com/jinzhu/gorm/dialects/kingbase"
	_ "kingbase.com/gokb"
)

type Account struct {
	ID   int64  `gorm:"primary_key"`
	Name string `gorm:"size:64;not null"`
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() (err error) {
	dsn := "host=127.0.0.1 port=54321 user=demo password=demo_password dbname=demo sslmode=disable get_last_insert_id=yes"
	db, err := kingbase.Open(dsn)
	if err != nil {
		return fmt.Errorf("连接 KingbaseES: %w", err)
	}
	defer db.Close()

	tx := db.Begin()
	if tx.Error != nil {
		return fmt.Errorf("开启事务: %w", tx.Error)
	}
	defer func() {
		if rollbackErr := tx.Rollback().Error; err == nil && rollbackErr != nil {
			err = fmt.Errorf("回滚示例事务: %w", rollbackErr)
		}
	}()

	table := fmt.Sprintf("kb_demo_%d", time.Now().UnixNano())
	if err := kingbase.AutoMigrate(tx.Table(table), &Account{}); err != nil {
		return fmt.Errorf("创建示例表: %w", err)
	}

	account := Account{Name: "demo"}
	if err := tx.Table(table).Create(&account).Error; err != nil {
		return fmt.Errorf("写入记录: %w", err)
	}
	if account.ID == 0 {
		return fmt.Errorf("写入后未取得自增主键")
	}

	var saved Account
	if err := tx.Table(table).First(&saved, account.ID).Error; err != nil {
		return fmt.Errorf("查询记录: %w", err)
	}
	fmt.Printf("dialect=%s id=%d name=%s\n", db.Dialect().GetName(), saved.ID, saved.Name)
	return nil
}
```

示例默认使用 MySQL R3 的连接串。连接 Oracle R2 时，换用第 2.2 节中的 Oracle 连接串。若要从环境变量读取连接串，可导入 `os` 包并改用 `dsn := os.Getenv("KINGBASE_DSN")`。

在示例应用目录执行下列命令。

```bash
go mod tidy
go run .
```

运行成功时会输出类似 `dialect=kingbase-mysql id=1 name=demo` 的一行。Oracle 模式中的方言名为 `kingbase-oracle`，主键值以实际生成结果为准。

## 3. 连接、迁移和索引

### 3.1 打开连接与管理连接池

| 调用方式 | 用途 |
| --- | --- |
| `kingbase.Open(dsn)` | 使用默认驱动名 `kingbase`，由入口创建连接池并识别兼容模式。 |
| `kingbase.Open(driverName, dsn)` | 使用已注册的指定驱动名。 |
| `kingbase.Open(pool)` | 复用应用已经持有的 `*sql.DB`，例如在接入前已配置连接池的应用。 |

打开失败时，入口会关闭它通过 DSN 创建的池。传入的池在打开失败后仍由调用方关闭。打开成功后，GORM v1 的 `db.Close()` 会关闭底层 `*sql.DB`，多个组件共享连接池时请由应用统一管理其生命周期。

通过 `kingbase.SQLDB(db)` 取得连接池后，可调用标准库的 `SetMaxOpenConns`、`SetMaxIdleConns` 等方法。事务句柄无法提供连接池时，`kingbase.SQLDB` 会返回错误。已开启的事务请直接使用原来的事务句柄。

### 3.2 自动迁移与事务

`kingbase.AutoMigrate` 用于创建缺失的表、列和索引。变更现有列类型、删除列或重建现有索引时，请编写单独的迁移。元数据查询出错时，本次迁移会停止后续 DDL 并返回首个原始查询错误。复用连接池的其他业务操作仍可独立执行。

需要在指定 schema 建表时，可以用 `db.Table("app.accounts")` 指定已存在的 schema 和目标表。在显式事务中，请将事务句柄传给迁移函数。以下片段假设 `db` 是已打开的连接，`Account` 是要迁移的模型。

```go
tx := db.Begin()
if tx.Error != nil {
	return tx.Error
}
defer tx.Rollback()

if err := kingbase.AutoMigrate(tx.Table("app.accounts"), &Account{}); err != nil {
	return err
}
return tx.Commit().Error
```

上面的查询和 DDL 都使用同一事务。直接将普通连接池传给 `kingbase.AutoMigrate` 时，出错前已经完成的 DDL 可能保留。`db.Raw` 和 `db.Exec` 中的 SQL 应符合目标模式语法。传入绑定参数时，应用在 SQL 中使用 `?` 占位，GORM 会转换为方言的参数格式。

### 3.3 创建和删除索引

使用模型的 `index` 或 `unique_index` 标签创建索引。标签省略索引名时，方言会为转换中丢失中文、连字符等信息的自动名称追加稳定后缀。需要联合索引时，可在多个字段上使用相同的显式索引名。

删除索引时，请传入目标表和索引名。没有指定 schema 时，在当前 schema 中查找。删除前会核对索引归属，索引缺失、归属不符以及数据库拒绝删除都会返回错误。

```go
if err := kingbase.RemoveIndex(db.Table("app.accounts"), "idx_accounts_email"); err != nil {
	return err
}
```

## 4. MySQL R3 兼容模式

### 4.1 连接参数

在 DSN 中设置 `get_last_insert_id=yes`，以使用配套 `gokb` 的自增主键回填能力。原始 SQL 使用该模式支持的反引号标识符和 `?` 参数占位符。

### 4.2 使用示例

普通 `Create` 优先使用驱动返回的主键。主键原本为空、插入成功但驱动返回零值时，方言核对实际列定义，并在写入事务中为 `AUTO_INCREMENT` 列读取 `last_insert_id()`。原本为 `nil` 的指针主键也适用。

需要使用 `INSERT IGNORE` 时，在本次创建操作上设置 `gorm:insert_modifier` 并检查写入结果。是否命中重复键由表上的主键或唯一约束决定。

```go
func createAccountIfMissing(db *gorm.DB, account *Account) (bool, error) {
	result := db.Set("gorm:insert_modifier", "IGNORE").Create(account)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}
```

该函数使用 `github.com/jinzhu/gorm` 中的 `*gorm.DB`，返回值表示主记录是否实际插入。

命中重复键并跳过插入时，`RowsAffected` 为 `0`。实际插入后，方言只为原本为空且数据库列确为 `AUTO_INCREMENT` 的整数主键回填会话 ID。非自增列的数据库默认值会照常写入。如需读取这类默认主键，可按业务唯一键查询已写入的记录。也可在模型上显式标记 `AUTO_INCREMENT:false`，跳过自增回填。

### 4.3 已知限制

- 自增主键回填受 `int64` 范围限制。需要存取完整 `uint64` 范围时，可使用非自增的 `BIGINT UNSIGNED`。
- `INSERT IGNORE` 沿用 GORM v1 的回调流程。应用应按 `RowsAffected` 判断主记录是否实际插入。
- 非主键自增列若依赖后续另建的索引，请用显式 DDL 安排建表和索引顺序。

## 5. Oracle R2 兼容模式

### 5.1 连接参数

使用配套 Oracle 模式驱动和第 2.2 节的连接串。方言按模式使用双引号标识符和 `:1`、`:2` 等编号占位符，并通过 `RETURNING` 回填自增主键。

### 5.2 使用示例

自动迁移会为 `index` 和 `unique_index` 中的显式索引名加双引号，保留大小写。通过 `db.Table("app.accounts")` 指定 schema，标签中填索引名。例如，`gorm:"unique_index:uq-account-email"` 会创建名为 `uq-account-email` 的唯一索引。直接调用 `AddIndex` 或 `AddUniqueIndex` 时，特殊字符、保留字和需保留大小写的索引名应自行加双引号。

需要同步 Oracle 字段注释时，先为模型字段添加 `comment` 标签，例如 `gorm:"size:64;comment:账户名称"`，再使用 `NewOracleMigrator` 并检查返回句柄的 `Error`。

```go
if err := kingbase.NewOracleMigrator(db).AutoMigrate(&Account{}).Error; err != nil {
	return err
}
```

使用 `kingbase.AutoMigrate` 或 `NewOracleMigrator` 新建列时，明确的模型关联可让 `uint64` 外键与多对多中间表列沿用所引用列的基类型。普通外键也可用 `type` 标签显式指定类型。

### 5.3 已知限制

- 自增 `uint64` 主键使用有符号的 `BIGINT IDENTITY` 序列，生成值上限为 `MaxInt64`。需要存取完整 `uint64` 范围时，可使用非自增的 `NUMBER(20)`。
- 已建外键列的类型、已有索引的定义和旧版折叠为小写的索引名，应在升级时单独核对并迁移。自动迁移按名称判断已有索引。

## 6. 迁移与排错

### 6.1 已有应用的调用调整

| 现有调用 | 接入后的推荐调用 | 原因 |
| --- | --- | --- |
| `gorm.Open(...)` | `kingbase.Open(dsn)` 或 `kingbase.Open(pool)` | 初始化时识别兼容模式，并直接返回探测错误。 |
| `db.AutoMigrate(&Model{}).Error` | `kingbase.AutoMigrate(db, &Model{})` | 查询表、列或索引失败时，返回原始元数据错误。事务内可直接传入 `tx`。 |
| `kingbase.MetadataError(db)` | 检查 `kingbase.AutoMigrate` 的返回值 | 元数据错误按次在迁移调用中返回。 |
| `db.Table("accounts").RemoveIndex(name).Error` | `kingbase.RemoveIndex(db.Table("accounts"), name)` | 校验索引归属，返回查询和删除错误。 |

业务层继续使用 GORM v1 的 `Create`、`First`、`Model` 和 `Delete` 等接口。已有自定义 SQL、类型标签或显式 schema 的应用，应在目标模式下验证这些用法。若旧版曾将多个应独立唯一的列建成一个联合索引，先检查数据是否满足各列的唯一性，再单独迁移索引。

### 6.2 常见问题

| 现象 | 排查方法 |
| --- | --- |
| `sql: unknown driver "kingbase"` | 确认应用已通过 `_ "kingbase.com/gokb"` 注册驱动，且 `go.mod` 指向实际解压目录。 |
| `kingbase: read database_mode` | 检查 DSN、网络、账号和驱动。用同一账号确认可以连接并执行 `SHOW database_mode`。 |
| `kingbase: unsupported database_mode` | 检查 DSN 是否指向预期实例，确认服务端返回 `mysql` 或 `oracle`。 |
| MySQL 写入后主键为零 | 检查配套驱动和 `get_last_insert_id=yes`，核对列是否自增、模型主键标签及插入前的主键值。使用 `INSERT IGNORE` 时先看 `RowsAffected`。 |
| 迁移找不到表、列或索引 | 核对当前 schema、对象实际名称、Oracle 模式下的大小写和引号，以及账号访问对象的权限。 |
| 删除索引时报缺失、归属冲突或依赖错误 | 核对索引所属表、schema 和实际名称。若索引用于约束，按目标实例的 DDL 管理相应约束。 |

## 7. 在源码仓库中运行测试

在包含 Kingbase 方言的 GORM 仓库根目录执行以下命令，将示例路径改为本机 `gokb` 驱动的模块目录。

```bash
go mod edit -replace=kingbase.com/gokb=/opt/kingbase/gokb
go mod tidy
go test -tags=kingbase_test -mod=readonly ./dialects/kingbase/test/unit ./dialects/kingbase/test/testutil
```

`go mod tidy` 会根据源码和测试的导入关系更新仓库的 `go.mod` 和 `go.sum`。切换 MySQL 和 Oracle 模式时，先更新驱动路径，再重新执行上述命令。

两种模式的真库验收命令见[适配测试说明](README_zh-CN.md#7-测试)。GORM v1 的通用行为可查阅[官方连接指南](https://v1.gorm.io/docs/connecting_to_the_database.html)、[事务指南](https://v1.gorm.io/docs/transactions.html)和[迁移指南](https://v1.gorm.io/docs/migration.html)。

# Kingbase GORM V1 数据类型测试

## 文件与用例命名

新测试使用 `<模式>_<功能>_test.go`，共享执行器使用 `<功能>_test.go`；测试数据使用 `<模式>_<功能>_cases.go`。文件名描述实际功能，不使用 `step1`、`remaining` 等阶段性名称。

所有测试文件及 `testutil` 辅助文件均须有简要文件头，说明测试对象和覆盖范围；保留构建标签及其后的空行。每个具名函数和方法（包括测试入口、基准、辅助函数、模型 Hook、`TableName`、`Scanner` 和 `Valuer`）前均须有简要注释，说明测试目标或辅助职责，注释以函数名开头。

函数名使用“被测对象 + 行为或边界”，基准名使用 `BenchmarkKingbase<操作>`。避免 `unit_plan_test.go`、`TestPlan` 等无法看出测试内容的名称；重命名时同步更新文档和 `-run` / `-bench` 筛选条件。

命名示例：

| 文件 | 测试入口 | 覆盖内容 |
| --- | --- | --- |
| `integration/mysql_schema_constraints_test.go` | `TestKingbaseMySQLMode_SchemaConstraints` | 索引、列、默认值、非空、唯一及外键约束变更 |
| `integration/mysql_count_insert_ignore_index_test.go` | `TestKingbaseMySQLMode_CountInsertIgnoreAndIndexNames` | HAVING 计数、无符号主键 INSERT IGNORE、特殊索引名 |
| `regression/official_callback_registration_hooks_test.go` | `TestOfficialCallbackRegistrationAndModelHooks` | 回调注册与顺序、替换、删除及模型 Hook |
| `nonfunctional/batch_pagination_benchmark_test.go` | `BenchmarkKingbaseGORMCRUD` / `BenchmarkKingbaseRawSQLCRUD` | ORM 与原生 SQL 的 CRUD 基准 |

| 文件 | 职责 |
| --- | --- |
| `integration/mysql_data_type_crud_test.go` | MySQL 模式数据类型 CRUD 入口 |
| `integration/oracle_data_type_crud_test.go` | Oracle 模式数据类型 CRUD 入口 |
| `integration/data_type_crud_test.go` | 独立表、模型、CRUD 和回读断言 |
| `unit/data_type_mapping_test.go` | 无数据库环境下逐项验证方言类型声明 |
| `testutil/data_type_cases.go` | 默认映射、可空值、JSON 和 UUID 测试数据 |
| `testutil/mysql_data_type_cases.go` | MySQL 显式类型测试数据 |
| `testutil/oracle_data_type_cases.go` | Oracle 显式类型及别名测试数据 |
| `testutil/data_type_time.go` | 按 SQL 类型语义比较日期、时间和绝对时刻 |

真实库用例名称：`TestKingbase<模式>Mode_DataTypeCRUD/<Default或Explicit>/<类型>`。

例如 `TestKingbaseMySQLMode_DataTypeCRUD/Explicit/Decimal`。每个类型单独报告结果，使用独立表，不依赖其他类型的执行结果。整数主键只用于定位记录，不把主键字段的读写计入被测类型的覆盖。

## 每个类型的验收项

1. 按实际 Go 字段及 GORM 标签检查方言声明与预期完全一致；使用 ORM 建表，查询并记录数据库实际目录类型。
2. 使用 ORM Create 插入，检查影响 1 行；用全新模型按主键回读，比较类型值与主键。
3. 创建另一条对照记录；每次 Updates 后用全新模型回读新值，并检查对照记录未改变。
4. 使用 ORM Delete，检查影响 1 行；再次查询必须返回 RecordNotFound，物理记录数必须为 0；对照记录仍存在且值未改变。
5. 清理表并检查清理错误。驱动错误由现有日志观察器核验，不能以另一条 SQL 重试替代失败操作。

整数包含边界值和零值，浮点数包含正数、零和负数，布尔值包含 true/false；字符串包含中文及更新后的不同内容，二进制包含 `0x00` 和 `0xff`。可空字段包含“非 NULL → NULL → 非 NULL”，更新使用 map 显式传递零值。精确小数用字符串读写，避免浮点舍入；JSON 按解析后的内容比较。

DATE/DATETIME 及 Oracle 不带时区的 TIMESTAMP 按年月日、时分秒和纳秒字段比较，不把驱动附加的 Location 当作存储值；TIME 比较时分秒和纳秒。MySQL TIMESTAMP、Oracle 带时区 TIMESTAMP 按绝对时刻比较，必须保留时区换算和精度断言，不能统一忽略时区。

本轮不覆盖 MySQL BIT(8)。该用例的零值服务端载荷与客户端编码仍不一致，未完成真实库 CRUD 验证，已按测试范围调整移除；不得计为通过项。其余数据类型用例继续执行。

## 覆盖矩阵

| 模式 | 默认映射用例 | 显式类型用例 | CRUD 独立用例合计 |
| --- | ---: | ---: | ---: |
| MySQL | 28 | 35 | 63 |
| Oracle | 28 | 24 | 52 |
| 合计 | 56 | 59 | 115 |

以上为用例设计数量，不是通过数量。

### 默认映射

这些用例不写 `type:`；`StringSize`、`LongString`、`BytesSize`、`LongBytes` 仅通过 `size:` 验证默认映射的长度分支。

| Go 字段 / 用例 | MySQL 预期声明 | Oracle 预期声明 |
| --- | --- | --- |
| bool | boolean | boolean |
| int | int | 64 位平台 bigint；32 位平台 integer |
| int8 | tinyint | integer |
| int16、int32 | int | integer |
| int64 | bigint | bigint |
| uint、uint32 | int unsigned | bigint |
| uint8 | tinyint unsigned | integer |
| uint16 | int unsigned | integer |
| uint64 | bigint unsigned | number(20) |
| float32 | double | binary_float |
| float64 | double | binary_double |
| string | varchar(255) | text |
| string，size:64 | varchar(64) | varchar2(64) |
| string，size:65532 | longtext | text |
| []byte | varbinary(255) | bytea |
| []byte，size:64 | varbinary(64) | bytea |
| []byte，size:65532 | longblob | bytea |
| time.Time | DATETIME NULL | timestamp with time zone |
| *string | varchar(255) | text |
| *time.Time | DATETIME NULL | timestamp with time zone |
| sql.NullString | varchar(255) | text |
| sql.NullInt64 | bigint | bigint |
| sql.NullFloat64 | double | binary_double |
| sql.NullBool | boolean | boolean |
| json.RawMessage | varbinary(255) | jsonb |
| UUID，带 Scanner/Valuer 的命名 [16]byte | varbinary(255) | uuid |

MySQL 的默认 JSON/UUID 载体映射为二进制列，不能把它们写成“默认映射到原生 JSON/UUID”。DECIMAL、CHAR、CLOB 等没有独立 Go 默认映射的 SQL 类型，以相应 Go 载体默认映射和显式 SQL 类型两组用例分别验证，不伪造默认映射。

### 显式指定类型

| 类型族 | MySQL | Oracle |
| --- | --- | --- |
| 整数 | tinyint、smallint、mediumint、int、bigint；每种另有 unsigned 用例 | integer、bigint |
| 布尔、浮点 | boolean、float、double | boolean、binary_float、binary_double |
| 精确小数 | decimal(20,4)、numeric(12,2) | number(20,4)、decimal(20,4) 别名、numeric(12,2) 别名 |
| 字符串 | char(4)、varchar(64)、tinytext、text、mediumtext、longtext | char(4)、varchar2(64)、nvarchar2(64)、varchar(64) 别名、text、clob |
| 二进制 | binary(4)、varbinary(64)、tinyblob、blob、mediumblob、longblob | bytea、blob |
| JSON / UUID | json | json、jsonb、uuid |
| 日期时间 | date、time、datetime、timestamp、year | date、timestamp、timestamp(6) with time zone、datetime 别名 |
| 其他及可空载体 | enum、sql.NullString + text | sql.NullString + varchar2(64) |

## 执行

所有命令在 GORM 项目根目录执行。先按照 `../README_zh-CN.md` 的驱动配置分别生成本机临时 modfile，本文约定 MySQL 使用 `go.kingbase.mysql.local.mod`，Oracle 使用 `go.kingbase.oracle.local.mod`。两份文件分别指向对应版本的 gokb 驱动，不修改根目录公共依赖；本机临时 `.mod/.sum` 文件在提交前删除。

```bash
# 离线验证类型映射，不能据此判定真实库 CRUD 通过
go test -tags=kingbase_test -modfile=go.kingbase.mysql.local.mod -mod=readonly -v \
  ./dialects/kingbase/test/unit -run '^TestKingbaseDataTypeMappings$'

# MySQL：配置 KINGBASE_MYSQL_DSN
REQUIRE_KINGBASE_DB=1 go test -tags=kingbase_test \
  -modfile=go.kingbase.mysql.local.mod -mod=readonly -v -count=1 \
  ./dialects/kingbase/test/integration -run '^TestKingbaseMySQLMode_DataTypeCRUD$'

# Oracle：配置 KINGBASE_ORACLE_DSN
REQUIRE_KINGBASE_DB=1 go test -tags=kingbase_test \
  -modfile=go.kingbase.oracle.local.mod -mod=readonly -v -count=1 \
  ./dialects/kingbase/test/integration -run '^TestKingbaseOracleMode_DataTypeCRUD$'
```

验收必须设置 `REQUIRE_KINGBASE_DB=1`，连接失败应报告失败。未设置时现有连接工具允许跳过集成测试，SKIP 不能计为 CRUD 通过。本矩阵描述代码中的测试项；实际执行结果以对应模式真实库报告为准。

集成测试必须通过 `KINGBASE_MYSQL_DSN` 或 `KINGBASE_ORACLE_DSN`（也可共用 `KINGBASE_DSN`）显式配置连接；未配置时默认跳过，设置 `REQUIRE_KINGBASE_DB=1` 时则失败。请使用隔离的测试数据库或 schema。

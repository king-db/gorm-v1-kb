package kingbase

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
)

var simpleIndexIdentifier = regexp.MustCompile(`^[A-Za-z0-9]+(_[A-Za-z0-9]+)*$`)

// distinguishIndexName 为会被 GORM V1 命名器改写的匿名索引保留区分信息。
func distinguishIndexName(name, kind, tableName string, fields []string) string {
	// GORM V1 的匿名索引逐列命名，显式索引名不会经过 BuildKeyName。
	if (kind != "idx" && kind != "uix") || len(fields) != 1 {
		return name
	}
	schema, table := splitSchemaTable(tableName)
	if (schema == "" || simpleIndexIdentifier.MatchString(schema)) &&
		simpleIndexIdentifier.MatchString(table) && simpleIndexIdentifier.MatchString(fields[0]) {
		return name
	}

	// 分别编码各部分，避免原始表名和列名拼接后丢失边界。
	identity := strconv.Quote(kind) + strconv.Quote(tableName) + strconv.Quote(fields[0])
	digest := sha256.Sum256([]byte(identity))
	return strings.TrimRight(name, "_") + "__" + hex.EncodeToString(digest[:10])
}

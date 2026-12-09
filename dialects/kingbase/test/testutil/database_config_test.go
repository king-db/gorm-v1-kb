//go:build kingbase_test
// +build kingbase_test

package testutil

import (
	"os"
	"strings"
	"testing"

	kb "github.com/jinzhu/gorm/dialects/kingbase"
)

func TestConnectionConfigRequiresExplicitDSN(t *testing.T) {
	keys := []string{"KINGBASE_DSN", "KINGBASE_MYSQL_DSN", "KINGBASE_ORACLE_DSN"}
	for _, key := range keys {
		old, present := os.LookupEnv(key)
		defer func(k, v string, ok bool) {
			if ok {
				_ = os.Setenv(k, v)
			} else {
				_ = os.Unsetenv(k)
			}
		}(key, old, present)
	}
	setTestEnv := func(t *testing.T, key, value string) {
		t.Helper()
		if err := os.Setenv(key, value); err != nil {
			t.Fatal(err)
		}
	}
	setTestEnv(t, "KINGBASE_DSN", "")
	setTestEnv(t, "KINGBASE_MYSQL_DSN", "")
	setTestEnv(t, "KINGBASE_ORACLE_DSN", "")
	for _, mode := range []kb.KbMode{kb.KbModeMySQL, kb.KbModeOracle} {
		_, dsn := connectionConfig(mode)
		if dsn != "" {
			t.Errorf("%s: unexpected default DSN", mode)
		}
	}
	setTestEnv(t, "KINGBASE_MYSQL_DSN", "host=example")
	_, dsn := connectionConfig(kb.KbModeMySQL)
	if !strings.Contains(dsn, "get_last_insert_id=yes") {
		t.Errorf("MySQL driver option missing: %q", dsn)
	}
}

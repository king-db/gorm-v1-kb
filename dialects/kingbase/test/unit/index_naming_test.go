//go:build kingbase_test
// +build kingbase_test

package kingbase_test

import (
	"strings"
	"testing"

	"github.com/jinzhu/gorm"
	kb "github.com/jinzhu/gorm/dialects/kingbase"
)

func TestKingbaseAnonymousIndexNamesDistinguishLossyIdentifiers(t *testing.T) {
	for _, mode := range []kb.KbMode{kb.KbModeMySQL, kb.KbModeOracle} {
		t.Run(string(mode), func(t *testing.T) {
			dialect := kb.NewKingbaseDialect(mode)
			for _, kind := range []string{"idx", "uix"} {
				for _, pair := range [][2]string{
					{"邮箱", "手机"},
					{"user-id", "user_id"},
					{strings.Repeat("column_", 20) + "邮箱", strings.Repeat("column_", 20) + "手机"},
				} {
					first := dialect.BuildKeyName(kind, "users", pair[0])
					second := dialect.BuildKeyName(kind, "users", pair[1])
					if first == second || len(first) > 63 || len(second) > 63 {
						t.Errorf("%s index names for %q and %q: %q and %q", kind, pair[0], pair[1], first, second)
					}
					if again := kb.NewKingbaseDialect(mode).BuildKeyName(kind, "users", pair[0]); again != first {
						t.Errorf("unstable name for %q: %q and %q", pair[0], first, again)
					}
				}
				if first, second := dialect.BuildKeyName(kind, "用户", "email"), dialect.BuildKeyName(kind, "商户", "email"); first == second {
					t.Errorf("%s index names from different Chinese tables collide: %q", kind, first)
				}
				if got := dialect.BuildKeyName(kind, "app.users", "user_id"); got != kind+"_app_users_user_id" {
					t.Errorf("ordinary index name changed: %q", got)
				}
			}
			wantForeignKey := (gorm.DefaultForeignKeyNamer{}).BuildKeyName("fk", "用户", "邮箱")
			if got := dialect.BuildKeyName("fk", "用户", "邮箱"); got != wantForeignKey {
				t.Errorf("foreign key name changed: got %q, want %q", got, wantForeignKey)
			}
		})
	}
}

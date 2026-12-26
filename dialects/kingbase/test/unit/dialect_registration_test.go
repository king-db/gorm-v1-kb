//go:build kingbase_test
// +build kingbase_test

package kingbase_test

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jinzhu/gorm"
	kb "github.com/jinzhu/gorm/dialects/kingbase"
)

func TestKingbaseRegisterIsIdempotent(t *testing.T) {
	registered := make(map[string]gorm.Dialect)
	for _, name := range []string{kb.DialectKingbase, testDialectKingbaseMySQL, testDialectKingbaseOracle} {
		dialect, ok := gorm.GetDialect(name)
		if !ok {
			t.Fatalf("dialect %q was not registered at package initialization", name)
		}
		registered[name] = dialect
	}
	kb.Register()
	for name, want := range registered {
		if got, _ := gorm.GetDialect(name); got != want {
			t.Fatalf("repeated Register replaced dialect %q", name)
		}
	}

	mysql, mysqlMock, closeMySQL := openAutoMockGorm(t, "mysql")
	defer closeMySQL()
	oracle, oracleMock, closeOracle := openAutoMockGorm(t, "oracle")
	defer closeOracle()

	start, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		<-start
		for i := 0; i < 64; i++ {
			kb.Register()
		}
	}()
	close(start)
	for i := 0; i < 64; i++ {
		if got := mysql.New().Dialect().GetName(); got != testDialectKingbaseMySQL {
			t.Errorf("cloned MySQL mode uses dialect %q", got)
		}
		if got := oracle.New().Dialect().GetName(); got != testDialectKingbaseOracle {
			t.Errorf("cloned Oracle mode uses dialect %q", got)
		}
	}
	<-done
	for _, mock := range []sqlmock.Sqlmock{mysqlMock, oracleMock} {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestKingbaseRegisterPreservesNativeMySQLCallbacks(t *testing.T) {
	kb.Register()
	db, mock, close := openMockGorm(t, "mysql")
	defer close()
	row := metadataTrackingModel{Name: "native"}
	mock.ExpectBegin()
	mock.ExpectExec("^INSERT INTO `events`").WithArgs(row.Name).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if result := db.Table("events").Create(&row); result.Error != nil || result.RowsAffected != 1 || row.ID != 0 {
		t.Fatalf("native MySQL Create: id=%d rows=%d error=%v", row.ID, result.RowsAffected, result.Error)
	}
	mock.ExpectQuery(`^SELECT \?$`).WithArgs(7).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(7))
	var value int
	if err := db.Raw("SELECT ?", 7).Row().Scan(&value); err != nil || value != 7 {
		t.Fatalf("native MySQL Row: value=%d error=%v", value, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

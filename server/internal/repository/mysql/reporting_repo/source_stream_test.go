package reporting_repo

import (
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"

	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
)

func TestStreamSourcePayloadsUsesAsciiLiteralOnMySQL(t *testing.T) {
	rawDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer rawDB.Close()
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: rawDB, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(regexp.QuoteMeta("LEFT JOIN pulse_payload_owners owner ON owner.id=CONCAT(_ascii'source:',src.id)")).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "session_key", "client_id", "home_id", "source_kind", "revision", "collected_at_ms", "digest", "payload", "part_index", "body",
		}))
	if err := StreamSourcePayloads(t.Context(), db.Table("pulse_session_sources AS src"), "", 10, func(reporting_do.SessionSource) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

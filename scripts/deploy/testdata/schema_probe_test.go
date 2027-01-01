package model

import (
	"os"
	"regexp"
	"testing"

	"github.com/QuantumNous/new-api/common"
)

// Only compiled in disposable exports of the two release commits. Never inherit
// an application DSN or expose the scratch cluster on a TCP interface.
func TestIsolatedReleaseSchema(t *testing.T) {
	socket := os.Getenv("REPLAY_SOCKET")
	if !regexp.MustCompile(`^/tmp/newapi-pg\.[a-z0-9_]{8}$`).MatchString(socket) {
		t.Fatal("expected isolated PostgreSQL socket")
	}
	common.IsMasterNode = true
	common.RedisEnabled = false
	common.BatchUpdateEnabled = false
	t.Setenv("LOG_SQL_DSN", "")
	for _, db := range []string{"clean", "upgrade"} {
		t.Setenv("SQL_DSN", "postgres://review@/"+db+"?host="+socket+"&port=55436&sslmode=disable")
		if err := InitDB(); err != nil {
			t.Fatal(err)
		}
		if err := InitLogDB(); err != nil {
			t.Fatal(err)
		}
		var actual string
		if err := DB.Raw("SELECT current_database()").Scan(&actual).Error; err != nil || actual != db {
			t.Fatal("unexpected isolated database")
		}
		conn, err := DB.DB()
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

package notice

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/jobs"
	"dragz-admin/backend/internal/store"
)

func TestPublishDueNoticesRunsWithBypass(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	wrapped := &store.DB{DB: db}

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT COALESCE\(\(SELECT enabled FROM sys_plugin`).
		WillReturnRows(sqlmock.NewRows([]string{"allowed"}).AddRow(true))
	mock.ExpectExec(`UPDATE sys_notice`).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()

	output, err := publishDueNotices(context.Background(), jobs.JobEnv{DB: wrapped}, jobs.JobInvocation{Payload: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatalf("publish due notices: %v", err)
	}
	if output != "affected 2 records" {
		t.Fatalf("output = %q", output)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestPublishDueNoticesSkipsWhenPluginDisabled(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	wrapped := &store.DB{DB: db}

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT COALESCE\(\(SELECT enabled FROM sys_plugin`).
		WillReturnRows(sqlmock.NewRows([]string{"allowed"}).AddRow(false))
	mock.ExpectCommit()

	output, err := publishDueNotices(context.Background(), jobs.JobEnv{DB: wrapped}, jobs.JobInvocation{Payload: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatalf("publish due notices: %v", err)
	}
	if output != "notice plugin unavailable, skipped" {
		t.Fatalf("output = %q", output)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestJobsDeclaresPublishDue(t *testing.T) {
	defs := (Plugin{}).Jobs()
	if len(defs) != 1 || defs[0].Handler != "notice.publish_due" || defs[0].Run == nil {
		t.Fatalf("unexpected notice job definitions: %+v", defs)
	}
	if defs[0].PluginID != "" {
		t.Fatalf("plugin must not set PluginID itself: %q", defs[0].PluginID)
	}
}

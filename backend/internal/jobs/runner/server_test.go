package runner

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/hibiken/asynq"

	"dragz-admin/backend/internal/metrics"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/migrations"
)

func TestRunnerHTTPHealthAndMetrics(t *testing.T) {
	runner := &Runner{
		httpMetrics: metrics.New(),
		jobMetrics:  metrics.NewJobRegistry(),
		inspector:   fakeQueueInspector{},
		location:    time.FixedZone("CST", 8*60*60),
	}
	runner.jobMetrics.SetLeader(true)
	mux := runner.httpMux(true)

	health := httptest.NewRecorder()
	mux.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if health.Code != http.StatusOK || !strings.Contains(health.Body.String(), `"status":"ok"`) {
		t.Fatalf("unexpected health response: %d %s", health.Code, health.Body.String())
	}

	ready := httptest.NewRecorder()
	mux.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/api/ready", nil))
	if ready.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected not-ready before Run, got %d", ready.Code)
	}

	scrape := httptest.NewRecorder()
	mux.ServeHTTP(scrape, httptest.NewRequest(http.MethodGet, "/api/metrics", nil))
	for _, want := range []string{
		"dragz_job_scheduler_leader 1",
		`dragz_asynq_queue_tasks{queue="default",state="pending"} 4`,
		`dragz_asynq_queue_latency_seconds{queue="default"} 1.500000`,
	} {
		if !strings.Contains(scrape.Body.String(), want) {
			t.Errorf("scrape missing %q:\n%s", want, scrape.Body.String())
		}
	}
}

func TestRunnerMetricsCanBeDisabled(t *testing.T) {
	runner := &Runner{httpMetrics: metrics.New(), jobMetrics: metrics.NewJobRegistry()}
	response := httptest.NewRecorder()
	runner.httpMux(false).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/metrics", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", response.Code)
	}
}

type fakeQueueInspector struct {
	err error
}

func (f fakeQueueInspector) Queues() ([]string, error) { return []string{"default"}, f.err }
func (f fakeQueueInspector) GetQueueInfo(string) (*asynq.QueueInfo, error) {
	return &asynq.QueueInfo{Queue: "default", Pending: 4, Latency: 1500 * time.Millisecond}, f.err
}
func (f fakeQueueInspector) Close() error { return nil }

func TestRunnerQueueMetricFailureIsVisible(t *testing.T) {
	runner := &Runner{inspector: fakeQueueInspector{err: errors.New("redis down")}}
	response := httptest.NewRecorder()
	_, _ = runner.writeQueueMetrics(response, t.Context())
	if !strings.Contains(response.Body.String(), "dragz_asynq_queue_scrape_error 1") {
		t.Fatalf("missing scrape error metric: %s", response.Body.String())
	}
}

func TestCheckCoreSchemaRequiresAllCoreMigrations(t *testing.T) {
	files, err := migrations.List()
	if err != nil {
		t.Fatalf("list migrations: %v", err)
	}
	mockDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer mockDB.Close()
	runner := &Runner{db: &store.DB{DB: mockDB}}
	query := regexp.QuoteMeta(`SELECT version FROM schema_migration WHERE version = ANY($1)`)

	// Nothing applied yet: readiness must fail with the missing version named.
	mock.ExpectQuery(query).WithArgs(sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"version"}))
	if err := runner.checkCoreSchema(t.Context()); err == nil || !strings.Contains(err.Error(), files[0].Version) {
		t.Fatalf("expected missing migration error naming %s, got %v", files[0].Version, err)
	}

	// Every embedded migration recorded: ready.
	rows := sqlmock.NewRows([]string{"version"})
	for _, file := range files {
		rows.AddRow(file.Version)
	}
	mock.ExpectQuery(query).WithArgs(sqlmock.AnyArg()).WillReturnRows(rows)
	if err := runner.checkCoreSchema(t.Context()); err != nil {
		t.Fatalf("expected ready, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}

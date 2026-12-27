package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	"github.com/lib/pq"

	"dragz-admin/backend/migrations"
)

type queueInspector interface {
	Queues() ([]string, error)
	GetQueueInfo(string) (*asynq.QueueInfo, error)
	Close() error
}

func (r *Runner) ServeHTTP(ctx context.Context, host string, port int, metricsEnabled bool) error {
	if port <= 0 {
		return fmt.Errorf("jobs-runner HTTP port must be positive")
	}
	mux := r.httpMux(metricsEnabled)
	server := &http.Server{
		Addr:              fmt.Sprintf("%s:%d", host, port),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- server.ListenAndServe() }()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
		}
		return nil
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	}
}

func (r *Runner) httpMux(metricsEnabled bool) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeRunnerJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/api/ready", func(w http.ResponseWriter, req *http.Request) {
		if !r.running.Load() || r.db.PingContext(req.Context()) != nil || r.cache == nil || !r.cache.Ping() {
			writeRunnerJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready"})
			return
		}
		if r.coreSchemaCheck != nil {
			if err := r.coreSchemaCheck(req.Context()); err != nil {
				writeRunnerJSON(w, http.StatusServiceUnavailable, map[string]string{
					"status": "not_ready", "reason": "core_schema", "detail": err.Error(),
				})
				return
			}
		}
		writeRunnerJSON(w, http.StatusOK, map[string]any{
			"status": "ready", "schedulerLeader": r.leader.Load(), "timezone": r.location.String(),
		})
	})
	mux.HandleFunc("/api/metrics", func(w http.ResponseWriter, req *http.Request) {
		if !metricsEnabled {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = r.httpMetrics.WriteTo(w)
		_, _ = r.jobMetrics.WriteTo(w)
		_, _ = r.writeQueueMetrics(w, req.Context())
	})
	return mux
}

// checkCoreSchema reports whether every core migration embedded in this binary
// is recorded in schema_migration. jobs-runner does not run DDL; readiness must
// stay false until admin-api has applied the schema this binary expects.
func (r *Runner) checkCoreSchema(ctx context.Context) error {
	files, err := migrations.List()
	if err != nil {
		return err
	}
	versions := make([]string, 0, len(files))
	for _, file := range files {
		versions = append(versions, file.Version)
	}
	if len(versions) == 0 {
		return nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT version FROM schema_migration WHERE version = ANY($1)`, pq.Array(versions))
	if err != nil {
		return fmt.Errorf("read schema_migration: %w", err)
	}
	defer rows.Close()
	applied := make(map[string]bool, len(versions))
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return err
		}
		applied[version] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var missing []string
	for _, version := range versions {
		if !applied[version] {
			missing = append(missing, version)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("core migrations not applied: %s", strings.Join(missing, ", "))
	}
	return nil
}

func writeRunnerJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (r *Runner) writeQueueMetrics(w http.ResponseWriter, ctx context.Context) (int64, error) {
	queues, err := r.inspector.Queues()
	if err != nil {
		fmt.Fprintf(w, "# HELP dragz_asynq_queue_scrape_error Queue metrics scrape failure.\n# TYPE dragz_asynq_queue_scrape_error gauge\ndragz_asynq_queue_scrape_error 1\n")
		return 0, err
	}
	sort.Strings(queues)
	var written int64
	for _, name := range queues {
		info, err := r.inspector.GetQueueInfo(name)
		if err != nil {
			continue
		}
		for _, state := range []struct {
			name  string
			count int
		}{
			{"pending", info.Pending}, {"active", info.Active}, {"retry", info.Retry},
			{"scheduled", info.Scheduled}, {"archived", info.Archived},
		} {
			n, _ := fmt.Fprintf(w, "dragz_asynq_queue_tasks{queue=%q,state=%q} %d\n", name, state.name, state.count)
			written += int64(n)
		}
		n, _ := fmt.Fprintf(w, "dragz_asynq_queue_latency_seconds{queue=%q} %s\n", name, fmt.Sprintf("%f", info.Latency.Seconds()))
		written += int64(n)
	}
	return written, nil
}

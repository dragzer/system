package store

import (
	"context"
	"fmt"
	"strings"

	sqlcstore "dragz-admin/server/internal/store/sqlc"
)

// PageViewInput is one authenticated SPA navigation beacon.
type PageViewInput struct {
	TenantID  uint64
	UserID    uint64
	Path      string
	IP        string
	UserAgent string
}

// RecordPageView appends one page-enter row for workbench PV/UV charts.
// Empty or invalid paths are ignored so a noisy client cannot fill the table.
func (r *AuthRepository) RecordPageView(ctx context.Context, in PageViewInput) error {
	if in.UserID == 0 {
		return nil
	}
	path := truncate(strings.TrimSpace(in.Path), 500)
	if path == "" || !strings.HasPrefix(path, "/") || strings.Contains(path, "..") {
		return nil
	}
	// Public auth surfaces never run inside AdminLayout, but reject them anyway.
	if strings.HasPrefix(path, "/auth/") || path == "/auth" {
		return nil
	}
	q := sqlcstore.New(DBTX(ctx, r.db))
	err := q.RecordPageView(ctx, sqlcstore.RecordPageViewParams{
		TenantID:  in.TenantID,
		UserID:    in.UserID,
		Path:      path,
		Ip:        truncate(strings.TrimSpace(in.IP), 64),
		UserAgent: truncate(strings.TrimSpace(in.UserAgent), 1000),
	})
	if err != nil {
		return fmt.Errorf("record page view: %w", err)
	}
	return nil
}

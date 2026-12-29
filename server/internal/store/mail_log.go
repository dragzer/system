package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	sqlcstore "dragz-admin/server/internal/store/sqlc"
)

// Mail delivery outcomes. Kept in sync with sys_mail_log.status and the
// frontend status tag.
const (
	MailStatusSent    = "sent"
	MailStatusFailed  = "failed"
	MailStatusSkipped = "skipped"
)

// Mail sources distinguish invitation mail from the settings-page test send.
const (
	MailSourceInvite = "invite"
	MailSourceTest   = "test"
	MailSourceVerify = "verify"
)

// MailLog is one row of the outbound mail audit trail.
type MailLog struct {
	ID       uint64 `json:"id"`
	TenantID uint64 `json:"tenantId"`
	// MailConfigID is the sys_mail_config account the message went through;
	// 0 means a legacy row or no persisted account (unconfigured skip, or the
	// throwaway form-based test send). MailConfigName is snapshotted at send
	// time, so the audit trail survives deletion of the account.
	MailConfigID   uint64    `json:"mailConfigId"`
	MailConfigName string    `json:"mailConfigName"`
	Source         string    `json:"source"`
	Recipient      string    `json:"recipient"`
	Subject        string    `json:"subject"`
	Content        string    `json:"content"`
	Status         string    `json:"status"`
	Error          string    `json:"error"`
	CreatedAt      time.Time `json:"createdAt"`
	// SentAt is when the send attempt started (099). It differs from
	// CreatedAt by the SMTP conversation length; NULL for legacy rows.
	SentAt *time.Time `json:"sentAt"`
	// TemplateCode / TemplateLang snapshot which template (and language)
	// produced the message (100). Empty for legacy rows and the settings-page
	// test send that does not go through the template registry.
	TemplateCode string `json:"templateCode"`
	TemplateLang string `json:"templateLang"`
}

// MailLogInput is written after every send attempt. TenantID 0 means a
// platform-global message (the settings-page test mail). MailConfigID 0 means
// no persisted SMTP account was involved. SentAt is the attempt start time;
// nil means unknown (legacy writers).
type MailLogInput struct {
	TenantID       uint64
	MailConfigID   uint64
	MailConfigName string
	Source         string
	Recipient      string
	Subject        string
	Content        string
	Status         string
	Error          string
	SentAt         *time.Time
	TemplateCode   string
	TemplateLang   string
}

// MailLogFilter is the list page query.
type MailLogFilter struct {
	Keyword  string
	Status   string
	Page     int
	PageSize int
	// AllTenants is the super-admin platform view. It reads through the
	// BYPASSRLS handle so test mail (tenant 0) and every tenant's invitation
	// mail appear together; tenant requests leave it false.
	AllTenants bool
}

func mapMailLog(row sqlcstore.ListMailLogsRow) MailLog {
	return MailLog{
		ID:             uint64(row.ID),
		TenantID:       row.TenantID,
		MailConfigID:   row.MailConfigID,
		MailConfigName: row.MailConfigName,
		Source:         row.Source,
		Recipient:      row.Recipient,
		Subject:        row.Subject,
		Content:        row.Content,
		Status:         row.Status,
		Error:          row.Error,
		CreatedAt:      row.CreatedAt,
		SentAt:         nullTimePtr(row.SentAt),
		TemplateCode:   row.TemplateCode,
		TemplateLang:   row.TemplateLang,
	}
}

// LogMail appends one delivery attempt. It uses the platform identity so a
// background invite send can write the row after its tenant transaction has
// already ended; the explicit tenant_id still records the owner.
func (r *TenantRepository) LogMail(ctx context.Context, in MailLogInput) error {
	source := truncate(strings.TrimSpace(in.Source), 32)
	recipient := truncate(strings.TrimSpace(in.Recipient), 255)
	subject := truncate(strings.TrimSpace(in.Subject), 255)
	content := truncate(strings.TrimSpace(in.Content), 2000)
	status := strings.TrimSpace(in.Status)
	if status == "" {
		return fmt.Errorf("mail log requires an explicit status")
	}
	message := truncate(strings.TrimSpace(in.Error), 1000)
	configName := truncate(strings.TrimSpace(in.MailConfigName), 128)
	templateCode := truncate(strings.TrimSpace(in.TemplateCode), 64)
	templateLang := truncate(strings.TrimSpace(in.TemplateLang), 16)

	return r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		qt := sqlcstore.New(tx.Tx)
		return qt.InsertMailLog(ctx, sqlcstore.InsertMailLogParams{
			TenantID:       in.TenantID,
			MailConfigID:   in.MailConfigID,
			MailConfigName: configName,
			Source:         source,
			Recipient:      recipient,
			Subject:        subject,
			Content:        content,
			Status:         status,
			Error:          message,
			SentAt:         nullTimeFromPtr(in.SentAt),
			TemplateCode:   templateCode,
			TemplateLang:   templateLang,
		})
	})
}

// ListMailLogs returns one page of delivery attempts. RLS scopes a tenant
// request to its own rows; a platform request (bypass) sees everything.
func (r *TenantRepository) ListMailLogs(ctx context.Context, filter MailLogFilter) ([]MailLog, int64, error) {
	page, pageSize := normalizePage(filter.Page, filter.PageSize)
	keyword := strings.TrimSpace(filter.Keyword)
	pattern := ""
	if keyword != "" {
		pattern = "%" + keyword + "%"
	}
	status := strings.TrimSpace(filter.Status)

	var (
		items []MailLog
		total int64
	)
	// The tenant view must run inside the request transaction: RLS reads
	// app.tenant_id from the transaction's SET LOCAL, and a bare pool query
	// has no tenant session at all (it would see zero rows). The platform view
	// takes the opposite path — a fresh bypass transaction.
	run := r.sessionTx
	if filter.AllTenants {
		run = r.platformTx
	}
	err := run(ctx, func(ctx context.Context, tx *Tx) error {
		qt := sqlcstore.New(tx.Tx)
		count, err := qt.CountMailLogs(ctx, sqlcstore.CountMailLogsParams{Pattern: pattern, Status: status})
		if err != nil {
			return fmt.Errorf("count mail logs: %w", err)
		}
		total = count

		rows, err := qt.ListMailLogs(ctx, sqlcstore.ListMailLogsParams{
			Pattern:   pattern,
			Status:    status,
			RowLimit:  int32(pageSize),
			RowOffset: int32((page - 1) * pageSize),
		})
		if err != nil {
			return fmt.Errorf("list mail logs: %w", err)
		}
		items = make([]MailLog, 0, len(rows))
		for _, row := range rows {
			items = append(items, mapMailLog(row))
		}
		return nil
	})
	return items, total, err
}

func truncate(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	sqlcstore "dragz-admin/server/internal/store/sqlc"
)

// SmsTemplate is one row of sys_sms_template: the database half of a
// code-defined SMS scene template. The code, category and defaults live in
// internal/smstemplate; the row carries the operator-toggled enabled state,
// the per-scene provider template id override and audit stamps.
type SmsTemplate struct {
	ID                 uint64    `json:"-"`
	Code               string    `json:"code"`
	Category           string    `json:"category"`
	ProviderTemplateID string    `json:"providerTemplateId"`
	Enabled            bool      `json:"enabled"`
	UpdatedAt          time.Time `json:"updatedAt"`
	UpdatedBy          uint64    `json:"updatedBy"`
}

// SmsTemplateContent is one language override row. Absent rows mean "use the
// code default"; a row exists only after an operator saved an edit.
type SmsTemplateContent struct {
	Lang      string
	Content   string
	UpdatedAt time.Time
	UpdatedBy uint64
}

func mapSmsTemplate(row sqlcstore.SysSmsTemplate) SmsTemplate {
	return SmsTemplate{
		ID:                 uint64(row.ID),
		Code:               row.Code,
		Category:           row.Category,
		ProviderTemplateID: row.ProviderTemplateID,
		Enabled:            row.Enabled,
		UpdatedAt:          row.UpdatedAt,
		UpdatedBy:          row.UpdatedBy,
	}
}

// ListSmsTemplates returns every catalogue row ordered by id (registration
// order). Callers merge it with smstemplate.All so a missing seed row still
// surfaces with code defaults.
func (r *AuthRepository) ListSmsTemplates(ctx context.Context) ([]SmsTemplate, error) {
	q := r.platformQueries()
	if q == nil {
		return nil, ErrNotFound
	}
	rows, err := q.ListSmsTemplates(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]SmsTemplate, 0, len(rows))
	for _, row := range rows {
		items = append(items, mapSmsTemplate(row))
	}
	return items, nil
}

// SmsTemplateByCode loads one catalogue row. A missing row reports ErrNotFound.
func (r *AuthRepository) SmsTemplateByCode(ctx context.Context, code string) (SmsTemplate, error) {
	q := r.platformQueries()
	if q == nil {
		return SmsTemplate{}, ErrNotFound
	}
	row, err := q.GetSmsTemplateByCode(ctx, code)
	if errors.Is(err, sql.ErrNoRows) {
		return SmsTemplate{}, ErrNotFound
	}
	if err != nil {
		return SmsTemplate{}, err
	}
	return mapSmsTemplate(row), nil
}

// SmsTemplateContentsByCode returns every language override for one template
// keyed by language.
func (r *AuthRepository) SmsTemplateContentsByCode(ctx context.Context, code string) (map[string]SmsTemplateContent, error) {
	q := r.platformQueries()
	if q == nil {
		return nil, ErrNotFound
	}
	rows, err := q.ListSmsTemplateContentsByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	items := make(map[string]SmsTemplateContent, len(rows))
	for _, row := range rows {
		items[row.Lang] = SmsTemplateContent{
			Lang:      row.Lang,
			Content:   row.Content,
			UpdatedAt: row.UpdatedAt,
			UpdatedBy: row.UpdatedBy,
		}
	}
	return items, nil
}

// SmsTemplateContentRows returns every override row across all templates in a
// single query, ordered by template registration order then language. List
// callers group by Code instead of issuing one query per template.
type SmsTemplateContentRow struct {
	Code      string
	Lang      string
	Content   string
	UpdatedAt time.Time
	UpdatedBy uint64
}

func (r *AuthRepository) SmsTemplateContentRows(ctx context.Context) ([]SmsTemplateContentRow, error) {
	q := r.platformQueries()
	if q == nil {
		return nil, ErrNotFound
	}
	rows, err := q.ListAllSmsTemplateContents(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]SmsTemplateContentRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, SmsTemplateContentRow{
			Code:      row.Code,
			Lang:      row.Lang,
			Content:   row.Content,
			UpdatedAt: row.UpdatedAt,
			UpdatedBy: row.UpdatedBy,
		})
	}
	return items, nil
}

// SaveSmsTemplateContent upserts the override row for (code, lang) and, when
// providerTemplateID is non-nil, also records the per-scene provider template
// id override. An unknown template code reports ErrNotFound.
func (r *AuthRepository) SaveSmsTemplateContent(ctx context.Context, code, lang, content string, providerTemplateID *string, operatorID uint64) error {
	db := r.platformHandle()
	if db == nil {
		return ErrNotFound
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	qt := sqlcstore.New(tx.Tx)
	affected, err := qt.UpsertSmsTemplateContent(ctx, sqlcstore.UpsertSmsTemplateContentParams{
		Code:      code,
		Lang:      lang,
		Content:   content,
		UpdatedBy: operatorID,
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	if providerTemplateID != nil {
		if _, err := qt.SetSmsTemplateProviderID(ctx, sqlcstore.SetSmsTemplateProviderIDParams{
			Code:               code,
			ProviderTemplateID: *providerTemplateID,
			UpdatedBy:          operatorID,
		}); err != nil {
			return err
		}
	}
	if _, err := qt.TouchSmsTemplate(ctx, sqlcstore.TouchSmsTemplateParams{Code: code, UpdatedBy: operatorID}); err != nil {
		return err
	}
	return tx.Commit()
}

// SetSmsTemplateEnabled toggles one template. The handler enforces the
// DisableLocked guard; the store only persists.
func (r *AuthRepository) SetSmsTemplateEnabled(ctx context.Context, code string, enabled bool, operatorID uint64) error {
	q := r.platformQueries()
	if q == nil {
		return ErrNotFound
	}
	affected, err := q.SetSmsTemplateEnabled(ctx, sqlcstore.SetSmsTemplateEnabledParams{
		Code:      code,
		Enabled:   enabled,
		UpdatedBy: operatorID,
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteSmsTemplateContent removes one language override row, restoring the
// code default for that language. Used when a save normalizes to "no real
// difference". An unknown template code reports ErrNotFound.
func (r *AuthRepository) DeleteSmsTemplateContent(ctx context.Context, code, lang string, operatorID uint64) error {
	db := r.platformHandle()
	if db == nil {
		return ErrNotFound
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	qt := sqlcstore.New(tx.Tx)
	if _, err := qt.DeleteSmsTemplateContentByLang(ctx, sqlcstore.DeleteSmsTemplateContentByLangParams{Code: code, Lang: lang}); err != nil {
		return err
	}
	affected, err := qt.TouchSmsTemplate(ctx, sqlcstore.TouchSmsTemplateParams{Code: code, UpdatedBy: operatorID})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// ResetSmsTemplate deletes language overrides for code, restoring the code
// defaults. An empty lang clears every language; otherwise only that one row
// is removed.
func (r *AuthRepository) ResetSmsTemplate(ctx context.Context, code, lang string, operatorID uint64) error {
	db := r.platformHandle()
	if db == nil {
		return ErrNotFound
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	qt := sqlcstore.New(tx.Tx)
	if lang == "" {
		if _, err := qt.DeleteSmsTemplateContents(ctx, code); err != nil {
			return err
		}
	} else {
		if _, err := qt.DeleteSmsTemplateContentByLang(ctx, sqlcstore.DeleteSmsTemplateContentByLangParams{Code: code, Lang: lang}); err != nil {
			return err
		}
	}
	affected, err := qt.TouchSmsTemplate(ctx, sqlcstore.TouchSmsTemplateParams{Code: code, UpdatedBy: operatorID})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

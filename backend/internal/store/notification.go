package store

import (
	"context"
	"database/sql"
	"time"

	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// Notification is one row in a user's in-app inbox.
type Notification struct {
	ID        uint64     `json:"id"`
	UserID    uint64     `json:"userId"`
	Channel   string     `json:"channel"`
	Title     string     `json:"title"`
	Content   string     `json:"content"`
	BizType   string     `json:"bizType"`
	BizID     string     `json:"bizId"`
	Read      bool       `json:"read"`
	ReadAt    *time.Time `json:"readAt"`
	CreatedAt time.Time  `json:"createdAt"`
}

// SaveNotificationInput is the payload for one user-targeted notification.
type SaveNotificationInput struct {
	UserID  uint64
	Channel string
	Title   string
	Content string
	BizType string
	BizID   string
}

// CreateUserNotification inserts a notification for the user. Preferences were
// removed from the product surface, so delivery is no longer gated by channel.
func (r *AuthRepository) CreateUserNotification(ctx context.Context, input SaveNotificationInput) (Notification, bool, error) {
	row, err := r.queries.CreateNotification(ctx, sqlcstore.CreateNotificationParams{
		UserID: input.UserID, Channel: input.Channel, Title: input.Title,
		Content: input.Content, BizType: input.BizType, BizID: input.BizID,
	})
	if err != nil {
		return Notification{}, false, err
	}
	return notificationFromRow(row.ID, row.UserID, row.Channel, row.Title, row.Content, row.BizType, row.BizID, row.ReadAt, row.CreatedAt), true, nil
}

func notificationFromRow(id int64, userID uint64, channel, title, content, bizType, bizID string, readAt sql.NullTime, createdAt time.Time) Notification {
	return Notification{
		ID: uint64(id), UserID: userID, Channel: channel, Title: title,
		Content: content, BizType: bizType, BizID: bizID,
		Read: readAt.Valid, ReadAt: nullTimePtr(readAt), CreatedAt: createdAt,
	}
}

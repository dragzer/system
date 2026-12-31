package store

import (
	"testing"

	sqlcstore "dragz-admin/server/internal/store/sqlc"
)

func TestOAuth2ClientEnabledMirrorsStatus(t *testing.T) {
	for _, status := range []bool{true, false} {
		byID := mapOAuth2ClientByID(sqlcstore.GetOAuth2ClientByIDRow{Status: status})
		byClientID := mapOAuth2ClientByClientID(sqlcstore.GetOAuth2ClientByClientIDRow{Status: status})
		listed := mapOAuth2Client(sqlcstore.ListOAuth2ClientsRow{Status: status})
		for name, client := range map[string]OAuth2Client{
			"byID": byID, "byClientID": byClientID, "listed": listed,
		} {
			if client.Status != status || client.Enabled != status {
				t.Errorf("%s status=%v: got status=%v enabled=%v", name, status, client.Status, client.Enabled)
			}
		}
	}
}

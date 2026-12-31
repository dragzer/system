package sms

import (
	"strings"

	"dragz-admin/server/internal/validation"
)

// ValidatePhone reports whether phone is a valid SMS destination. It shares the
// platform-wide libphonenumber rule so the SMS layer, account handlers and the
// member plugin never disagree about which numbers are acceptable.
func ValidatePhone(phone string) bool {
	if strings.TrimSpace(phone) == "" {
		return false
	}
	return validation.ValidateMobile(phone) == nil
}

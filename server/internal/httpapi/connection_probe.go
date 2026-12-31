package httpapi

import "net/http"

// connectionTestCheck is one probe result returned by a "test connection"
// button. Key is a stable identifier; Detail carries technical context
// (HTTP status, error text, discovered endpoint) shown in the status dialog.
type connectionTestCheck struct {
	Key    string `json:"key"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// writeConnectionTestResult answers with a 200 envelope so the status dialog
// can render the failure detail in place instead of relying on a global toast.
func writeConnectionTestResult(w http.ResponseWriter, r *http.Request, checks ...connectionTestCheck) {
	allOK := true
	for _, check := range checks {
		if !check.OK {
			allOK = false
			break
		}
	}
	ok(w, r, map[string]any{"ok": allOK, "checks": checks})
}

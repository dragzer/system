package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWriteConnectionTestResult(t *testing.T) {
	tests := []struct {
		name   string
		checks []connectionTestCheck
		wantOK bool
	}{
		{
			name:   "passed probe",
			checks: []connectionTestCheck{{Key: "upload", OK: true}},
			wantOK: true,
		},
		{
			name:   "failed probe carries detail",
			checks: []connectionTestCheck{{Key: "upload", OK: false, Detail: "access denied"}},
			wantOK: false,
		},
		{
			name: "download failure fails the whole test",
			checks: []connectionTestCheck{
				{Key: "upload", OK: true},
				{Key: "download", OK: false, Detail: "download failed"},
			},
			wantOK: false,
		},
		{
			name: "upload and download both pass",
			checks: []connectionTestCheck{
				{Key: "upload", OK: true},
				{Key: "download", OK: true},
			},
			wantOK: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/system/storage-configs/1/test", nil)
			writeConnectionTestResult(rec, req, test.checks...)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
			}
			var envelope struct {
				Code int `json:"code"`
				Data struct {
					OK     bool                  `json:"ok"`
					Checks []connectionTestCheck `json:"checks"`
				} `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
				t.Fatal(err)
			}
			if envelope.Code != 0 {
				t.Fatalf("code = %d, want 0", envelope.Code)
			}
			if envelope.Data.OK != test.wantOK {
				t.Errorf("ok = %v, want %v", envelope.Data.OK, test.wantOK)
			}
			if len(envelope.Data.Checks) != len(test.checks) {
				t.Fatalf("checks = %+v, want %+v", envelope.Data.Checks, test.checks)
			}
			for i, want := range test.checks {
				if envelope.Data.Checks[i] != want {
					t.Errorf("checks[%d] = %+v, want %+v", i, envelope.Data.Checks[i], want)
				}
			}
		})
	}
}

package tesla

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/L480/tesla-http-api/internal/request"
)

func TestExchangeRefreshToken(t *testing.T) {
	tests := []struct {
		name       string
		file       string // empty means no file
		env        string
		failStatus int
		wantTried  []string
		wantStatus int
	}{
		{"no file uses configured token", "", "valid", 401, []string{"valid"}, 200},
		{"trailing newline in file is ignored", "valid\n", "old", 401, []string{"valid"}, 200},
		{"blank file uses configured token", "\n", "valid", 401, []string{"valid"}, 200},
		{"rejected file falls back to configured token", "old", "valid", 401, []string{"old", "valid"}, 200},
		{"same token is tried once", "old\r\n", "old", 401, []string{"old"}, 401},
		{"server error does not fall back", "old", "valid", 503, []string{"old"}, 503},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var tried []string
			original := connect
			defer func() { connect = original }()
			connect = func(e request.Endpoint) (*http.Response, error) {
				form, err := url.ParseQuery(e.Body)
				if err != nil {
					return nil, err
				}
				token := form.Get("refresh_token")
				tried = append(tried, token)
				status := http.StatusOK
				if token != "valid" {
					status = tt.failStatus
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			}

			path := filepath.Join(t.TempDir(), "refresh-token")
			if tt.file != "" {
				if err := os.WriteFile(path, []byte(tt.file), 0600); err != nil {
					t.Fatal(err)
				}
			}

			status, _, err := exchangeRefreshToken(Config{RefreshTokenFilePath: path, RefreshToken: tt.env})
			if err != nil {
				t.Fatal(err)
			}
			if status != tt.wantStatus || !reflect.DeepEqual(tried, tt.wantTried) {
				t.Errorf("got status %d, tried %q; want %d, %q", status, tried, tt.wantStatus, tt.wantTried)
			}
		})
	}
}

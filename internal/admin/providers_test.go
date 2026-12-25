package admin

import "testing"

// TestValidateUpstreamHost pins the P35 save-time rules: metadata always
// refused, private literals need the explicit opt-in, public hosts pass.
func TestValidateUpstreamHost(t *testing.T) {
	cases := []struct {
		baseURL string
		allow   bool
		wantErr bool
	}{
		{"https://api.example.com", false, false},
		{"http://127.0.0.1:11434", false, true},
		{"http://127.0.0.1:11434", true, false},
		{"http://192.168.1.10:8080", false, true},
		{"http://localhost:1234", false, true},
		{"http://169.254.169.254/latest", true, true},
		{"http://metadata.google.internal/", true, true},
		{"", false, false},
	}
	for _, tc := range cases {
		err := validateUpstreamHost(tc.baseURL, tc.allow)
		if (err != nil) != tc.wantErr {
			t.Errorf("validateUpstreamHost(%q, %t) err = %v, wantErr %t", tc.baseURL, tc.allow, err, tc.wantErr)
		}
	}
}

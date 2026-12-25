package config

import "testing"

func TestLoadHTTPRequiresAuthenticationOutsideLoopbackDevelopment(t *testing.T) {
	for _, tt := range []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"token required", nil, false},
		{"token supplied", map[string]string{"API_TOKEN": "local-test-token"}, true},
		{"loopback development", map[string]string{"DEV_INSECURE": "true"}, true},
		{"wildcard development", map[string]string{"DEV_INSECURE": "true", "HTTP_ADDR": "0.0.0.0:8080"}, false},
		{"IPv6 loopback development", map[string]string{"DEV_INSECURE": "true", "HTTP_ADDR": "[::1]:8080"}, true},
		{"invalid timeout", map[string]string{"API_TOKEN": "local-test-token", "HTTP_REQUEST_TIMEOUT": "0s"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadHTTP(func(key string) (string, bool) {
				value, ok := tt.env[key]
				return value, ok
			})
			if (err == nil) != tt.want {
				t.Fatalf("LoadHTTP error = %v, want success = %t", err, tt.want)
			}
		})
	}
}

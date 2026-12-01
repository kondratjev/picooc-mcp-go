package picooc

import "testing"

func TestAPIError(t *testing.T) {
	tests := []struct {
		name string
		err  *APIError
		want string
	}{
		{name: "message", err: &APIError{Code: 401, Message: "bad credentials"}, want: "picooc API error 401: bad credentials"},
		{name: "code only", err: &APIError{Code: 500}, want: "picooc API error 500"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Fatalf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

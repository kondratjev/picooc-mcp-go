package picooc

import "testing"

func TestSign(t *testing.T) {
	got := Sign("01234567-89AB-CDEF-0123-456789ABCDEF", "1756000000", "bodyIndexList", "i4.1.11.0")
	want := "7F2A5A956D7A7B70F29AA6A650916E35"
	if got != want {
		t.Fatalf("sign = %s, want %s", got, want)
	}
}

func TestParseTime(t *testing.T) {
	for _, raw := range []any{float64(1756000000), "1756000000", "2025-08-24T01:46:40Z", "2025-08-24"} {
		if _, ok := ParseTime(raw); !ok {
			t.Fatalf("ParseTime(%v) failed", raw)
		}
	}
}

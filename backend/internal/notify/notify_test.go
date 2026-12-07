package notify

import "testing"

func TestNormalizePhone(t *testing.T) {
	cases := map[string]string{
		"079 123 45 67":     "41791234567",
		"+41 79 123 45 67":  "41791234567",
		"0041791234567":     "41791234567",
		"+49 (151) 2345678": "491512345678",
	}
	for in, want := range cases {
		got, err := NormalizePhone(in, "41")
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := NormalizePhone("123", "41"); err == nil {
		t.Error("expected error for short number")
	}
}

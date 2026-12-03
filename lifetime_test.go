package container

import "testing"

func TestLifetime(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		input string
		want  Lifetime
	}{
		{"singleton", Singleton},
		{"scoped", Scoped},
		{"transient", Transient},
	} {
		got, err := ParseLifetime(tc.input)
		if err != nil {
			t.Fatalf("ParseLifetime(%q): %v", tc.input, err)
		}
		if got != tc.want {
			t.Errorf("ParseLifetime(%q): got %v, want %v", tc.input, got, tc.want)
		}
		if got.String() != tc.input {
			t.Errorf("String: got %q, want %q", got.String(), tc.input)
		}
	}
	if _, err := ParseLifetime("application"); err == nil {
		t.Error("ParseLifetime(application): got nil, want an error")
	}
}

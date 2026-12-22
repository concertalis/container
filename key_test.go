package container

import "testing"

func key(name string) Key {
	return Key{Type: name}
}

func TestKey(t *testing.T) {
	t.Parallel()

	plain := key("*postgres.Repository")
	if err := plain.Validate(); err != nil {
		t.Fatalf("Validate on a plain key: %v", err)
	}
	if got, want := plain.String(), "*postgres.Repository"; got != want {
		t.Errorf("String: got %q, want %q", got, want)
	}
	qualified := Key{Type: "repo.User", Qualifier: "readonly"}
	if err := qualified.Validate(); err != nil {
		t.Fatalf("Validate on a qualified key: %v", err)
	}
	if got, want := qualified.String(), "repo.User#readonly"; got != want {
		t.Errorf("String: got %q, want %q", got, want)
	}
	if !(Key{}).IsZero() {
		t.Error("IsZero on the zero key: got false, want true")
	}
	if plain.IsZero() {
		t.Error("IsZero on a plain key: got true, want false")
	}

	for _, tc := range []struct {
		name string
		key  Key
	}{
		{"empty type", Key{}},
		{"whitespace type", Key{Type: "repo User"}},
		{"hash in type", Key{Type: "repo.User#read"}},
		{"uppercase qualifier", Key{Type: "repo.User", Qualifier: "ReadOnly"}},
		{"leading separator", Key{Type: "repo.User", Qualifier: "-ro"}},
	} {
		if err := tc.key.Validate(); err == nil {
			t.Errorf("%s: got nil, want an error", tc.name)
		}
	}
}

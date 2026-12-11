package auth

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/config"
	"github.com/nebuloss/pipelette/internal/secret"
)

func TestPassword(t *testing.T) {
	h, _ := secret.HashIterations("pw", 10)
	us, err := New([]config.User{
		{Name: "test", Password: h, Backend: "echo"},
		{Name: "guest", Guest: true},
		{Name: "keyonly", Keys: []string{"ssh-ed25519 AAAA"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if u, ok := us.Password("test", "pw"); !ok || u.Backend != "echo" {
		t.Errorf("test/pw: %v %+v", ok, u)
	}
	for _, c := range [][2]string{{"test", "nope"}, {"nobody", "pw"}, {"keyonly", ""}, {"", ""}} {
		if _, ok := us.Password(c[0], c[1]); ok {
			t.Errorf("%q/%q accepted", c[0], c[1])
		}
	}
	if _, ok := us.Password("guest", "anything"); !ok {
		t.Error("guest refused")
	}
	if u, _ := us.Lookup("keyonly"); u.HasPassword() {
		t.Error("key-only user has a password")
	}
}

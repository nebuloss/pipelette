package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	xssh "golang.org/x/crypto/ssh"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/secret"
)

func newKey(t *testing.T) (line string, wire []byte) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := xssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return string(xssh.MarshalAuthorizedKey(k)), k.Marshal()
}

func TestPassword(t *testing.T) {
	h, _ := secret.HashIterations("pw", 10)
	line, _ := newKey(t)
	us, err := New([]model.Account{
		{Name: "test", Password: h, Backend: "echo"},
		{Name: "guest", Guest: true},
		{Name: "keyonly", Keys: []model.Key{{Line: line}}},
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

func TestPublicKey(t *testing.T) {
	line, wire := newKey(t)
	_, other := newKey(t)
	us, err := New([]model.Account{{Name: "k", Keys: []model.Key{{Line: line}}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := us.PublicKey("k", wire); !ok {
		t.Error("key refused")
	}
	if _, ok := us.PublicKey("k", other); ok {
		t.Error("other key accepted")
	}
	if _, ok := us.PublicKey("nobody", wire); ok {
		t.Error("unknown user accepted")
	}
}

func TestReplace(t *testing.T) {
	us, _ := New([]model.Account{{Name: "a", Guest: true}})
	if err := us.Replace([]model.Account{{Name: "b", Guest: true}, {Name: "bad", Keys: []model.Key{{Line: "ssh-ed25519 AAAA"}}}}); err == nil {
		t.Fatal("bad key accepted")
	}
	if _, ok := us.Lookup("a"); !ok {
		t.Error("a failed Replace changed the table")
	}
	if err := us.Replace([]model.Account{{Name: "b", Guest: true}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := us.Lookup("a"); ok {
		t.Error("a still there")
	}
	if _, ok := us.Password("b", "x"); !ok {
		t.Error("b refused")
	}
}

func TestOnlyFollowsReplace(t *testing.T) {
	us, err := New([]model.Account{{ID: 1, Name: "a", Guest: true}, {ID: 2, Name: "b", Guest: true}})
	if err != nil {
		t.Fatal(err)
	}
	v := us.Only([]int64{2, 3})
	if _, ok := v.Password("a", "x"); ok {
		t.Error("a signs in through a view limited to 2 and 3")
	}
	if _, ok := v.Password("b", "x"); !ok {
		t.Error("b refused")
	}
	if got := v.Names(); len(got) != 1 || got[0] != "b" || v.Len() != 1 {
		t.Errorf("names %v", got)
	}
	// Account 3 appears later: the view sees it at once.
	if err := us.Replace([]model.Account{{ID: 3, Name: "c", Guest: true}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.Lookup("c"); !ok {
		t.Error("c not seen through the view")
	}
	if err := v.Replace(nil); err == nil {
		t.Error("a view replaced its table")
	}
}

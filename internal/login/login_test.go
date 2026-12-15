package login

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/secret"
	"github.com/nebuloss/pipelette/internal/session"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func users(t *testing.T) *auth.Users {
	h, _ := secret.HashIterations("pw", 10)
	us, err := auth.New([]model.Account{{Name: "test", Password: h}})
	if err != nil {
		t.Fatal(err)
	}
	return us
}

// feed waits for each prompt before typing, as a person would.
func feed(t *testing.T, s *session.Session, out *syncBuf, steps [][2]string) {
	go func() {
		for _, st := range steps {
			deadline := time.Now().Add(5 * time.Second)
			for !strings.HasSuffix(out.String(), st[0]) {
				if time.Now().After(deadline) {
					t.Errorf("prompt %q never came; output %q", st[0], out.String())
					return
				}
				time.Sleep(time.Millisecond)
			}
			s.Input([]byte(st[1]))
		}
	}()
}

func TestPromptSuccessHidesPassword(t *testing.T) {
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out})
	feed(t, s, out, [][2]string{{"login: ", "test\r"}, {"Password: ", "pw\r"}})
	u, err := Prompt(context.Background(), s, users(t), Options{Banner: "hello\n"})
	if err != nil || u.Name != "test" || s.User() != "test" {
		t.Fatalf("%+v %v", u, err)
	}
	if got := out.String(); got != "hello\r\nlogin: test\r\nPassword: \r\n" {
		t.Errorf("output %q", got)
	}
}

func TestPromptFailures(t *testing.T) {
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out})
	feed(t, s, out, [][2]string{
		{"Password: ", "bad\r"},
		{"login: ", "test\r"}, {"Password: ", "worse\r"},
	})
	_, err := Prompt(context.Background(), s, users(t), Options{User: "test", Attempts: 2, Delay: time.Millisecond})
	if err != ErrFailed {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(out.String(), "Login incorrect") {
		t.Errorf("output %q", out.String())
	}
}

func guests(t *testing.T) *auth.Users {
	h, _ := secret.HashIterations("pw", 10)
	us, err := auth.New([]model.Account{{Name: "test", Password: h}, {Name: "menu"}})
	if err != nil {
		t.Fatal(err)
	}
	return us
}

func TestPromptNoPasswordCarriedName(t *testing.T) {
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out})
	u, err := Prompt(context.Background(), s, guests(t), Options{User: "menu"})
	if err != nil || u.Name != "menu" || s.User() != "menu" {
		t.Fatalf("%+v %v", u, err)
	}
	if got := out.String(); got != "" {
		t.Errorf("output %q", got)
	}
}

func TestPromptNoPasswordTypedName(t *testing.T) {
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out})
	feed(t, s, out, [][2]string{{"login: ", "menu\r"}})
	u, err := Prompt(context.Background(), s, guests(t), Options{})
	if err != nil || u.Name != "menu" {
		t.Fatalf("%+v %v", u, err)
	}
	if got := out.String(); got != "login: menu\r\n" {
		t.Errorf("output %q", got)
	}
}

func TestPromptUnknownNameStillAsksPassword(t *testing.T) {
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out})
	feed(t, s, out, [][2]string{{"Password: ", "x\r"}})
	_, err := Prompt(context.Background(), s, guests(t), Options{User: "nobody", Attempts: 1, Delay: time.Millisecond})
	if err != ErrFailed {
		t.Fatalf("got %v", err)
	}
}

func TestCheckOff(t *testing.T) {
	f, tr := false, true
	for _, c := range []struct {
		login   *bool
		account string
		ok      bool
	}{{nil, "", true}, {&tr, "", true}, {&f, "a", true}, {&f, "", false}, {nil, "a", false}, {&tr, "a", false}} {
		if err := CheckOff(c.login, c.account); (err == nil) != c.ok {
			t.Errorf("%v %q: %v", c.login, c.account, err)
		}
	}
}

func TestAs(t *testing.T) {
	s := session.New(session.Params{Protocol: "test", Output: &syncBuf{}})
	if u, err := As(s, guests(t), "test"); err != nil || u.Name != "test" || s.User() != "test" {
		t.Errorf("%+v %v", u, err)
	}
	if _, err := As(s, guests(t), "nobody"); err != ErrNoAccount {
		t.Errorf("nobody: %v", err)
	}
}

package smallsvc_test

import (
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/config"
	"github.com/nebuloss/pipelette/internal/pattern"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/smallsvc"
)

func start(t *testing.T) map[string]string {
	return plugintest.Start(t,
		config.Listener{Proto: "echo"},
		config.Listener{Proto: "discard"},
		config.Listener{Proto: "chargen"},
		config.Listener{Proto: "daytime"},
		config.Listener{Proto: "time"},
	)
}

func TestEcho(t *testing.T) {
	c := plugintest.Dial(t, start(t)["echo"])
	msg := "binary \x00\xff\r\n\x1b[0m ok"
	c.Send(msg)
	c.Expect(msg)
}

func TestDiscard(t *testing.T) {
	c := plugintest.Dial(t, start(t)["discard"])
	c.Send("anything")
	c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	buf := make([]byte, 1)
	if n, _ := c.Read(buf); n != 0 {
		t.Error("discard answered")
	}
}

func TestChargen(t *testing.T) {
	c := plugintest.Dial(t, start(t)["chargen"])
	got := c.Expect(string(pattern.ChargenLine(nil, 2)))
	want := string(pattern.ChargenLine(nil, 0)) + string(pattern.ChargenLine(nil, 1)) + string(pattern.ChargenLine(nil, 2))
	if got != want {
		t.Errorf("got %q", got)
	}
}

func TestDaytime(t *testing.T) {
	c := plugintest.Dial(t, start(t)["daytime"])
	out := c.ExpectClosed()
	if !strings.HasSuffix(out, "\r\n") {
		t.Fatalf("got %q", out)
	}
	if _, err := time.Parse(smallsvc.DaytimeFormat, strings.TrimSpace(out)); err != nil {
		t.Errorf("%q: %v", out, err)
	}
}

func TestTime(t *testing.T) {
	c := plugintest.Dial(t, start(t)["time"])
	out := c.ExpectClosed()
	if len(out) != 4 {
		t.Fatalf("got %d bytes", len(out))
	}
	got := binary.BigEndian.Uint32([]byte(out))
	if now := smallsvc.TimeValue(time.Now()); now-got > 5 {
		t.Errorf("time %d, now %d", got, now)
	}
}

// The examples of RFC 868.
func TestTimeValueRFC868(t *testing.T) {
	cases := []struct {
		date time.Time
		want uint32
	}{
		{time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC), 2208988800},
		{time.Date(1976, 1, 1, 0, 0, 0, 0, time.UTC), 2398291200},
		{time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC), 2524521600},
		{time.Date(1983, 5, 1, 0, 0, 0, 0, time.UTC), 2629584000},
	}
	for _, c := range cases {
		if v := smallsvc.TimeValue(c.date); v != c.want {
			t.Errorf("%s: %d, want %d", c.date.Format(time.DateOnly), v, c.want)
		}
	}
}

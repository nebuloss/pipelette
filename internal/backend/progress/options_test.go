package progress_test

import (
	"encoding/json"
	"testing"

	"github.com/nebuloss/pipelette/internal/backend/progress"
	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
)

func TestOptionsDescribed(t *testing.T) {
	_, info, err := plugin.Backends.Lookup("progress")
	if err != nil {
		t.Fatal(err)
	}
	plugintest.CheckFields(t, info, progress.Options{})
	if info.Landing == nil || info.Landing.Group != plugin.GroupFullScreen || info.Landing.Device != plugin.DeviceStream {
		t.Errorf("landing %+v", info.Landing)
	}
}

func TestBadOptions(t *testing.T) {
	for _, o := range []string{
		`{"fallback_term":"nosuch"}`, `{"esc_timeout_ms":0}`, `{"key_table":"wy60"}`,
		`{"charset":"ebcdic"}`, `{"line_drawing":"dots"}`, `{"numeric_format":"swiss"}`,
		`{"date_format":"ymd"}`, `{"unknown":1}`,
	} {
		if err := plugintest.Prepare(t, model.Listener{Name: "t", Proto: "telnet", Addr: "127.0.0.1:0", Backend: "progress", BackendOptions: json.RawMessage(o)}); err == nil {
			t.Errorf("%s accepted", o)
		}
	}
	if err := plugintest.Prepare(t, model.Listener{Name: "t", Proto: "telnet", Addr: "127.0.0.1:0", Backend: "progress",
		BackendOptions: json.RawMessage(`{"key_table":"vt220","charset":"iso-8859-15","line_drawing":"ascii","numeric_format":"american","date_format":"mdy"}`)}); err != nil {
		t.Errorf("good options refused: %v", err)
	}
}

package ibm5250

import (
	"bytes"
	"testing"

	"github.com/nebuloss/pipelette/internal/backend/forms"
	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
)

// Every panel a 5250 shows (the forms application's) renders at both
// screen sizes.
func TestPanelsRender(t *testing.T) {
	for _, sz := range [][2]int{{24, 80}, {27, 132}} {
		for _, name := range forms.Panels.Names("5250") {
			p, _ := forms.Panels.Panel("5250", name)
			s, err := form.Lay(p, form.Caps{Family: "5250", Rows: sz[0], Cols: sz[1], Labels: labels}, map[string]string{"USER": "a_b+c%"}, "")
			if err != nil {
				t.Errorf("%s at %dx%d: %v", name, sz[0], sz[1], err)
				continue
			}
			render(s, sz[0], sz[1], nil)
		}
	}
}

// The host's code page: text and fields read back are in it.
func TestCodePage(t *testing.T) {
	p := ebcdic.MustLookup("297")
	b := (&Stream{}).In(p).Text("àé§").RepeatTo(0, 5, 'é').Bytes()
	if want := append(p.Encode("àé§"), OrdRA, 1, 6, p.Encode("é")[0]); !bytes.Equal(b, want) {
		t.Errorf("297 stream % x, want % x", b, want)
	}
	if bytes.Equal(b[:3], ebcdic.Encode("àé§")) {
		t.Error("written in 037")
	}
	in, err := ParseInputIn(append([]byte{1, 1, 0xF1, OrdSBA, 5, 10}, p.Encode("café")...), p)
	if err != nil || len(in.Fields) != 1 || in.Fields[0].Text != "café" {
		t.Errorf("read back in 297: %+v %v", in, err)
	}
}

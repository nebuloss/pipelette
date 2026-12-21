package term

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/term/screen"
)

// blockFile is ibm.json: the block displays and printers, which have no
// terminfo.
type blockFile struct {
	// Specs are the documents of each block family, for all its types.
	Specs map[plugin.BlockFamily][]plugin.Spec `json:"specs"`
	Types []blockType                          `json:"types"`
}

type blockType struct {
	Term    string               `json:"term"`
	Class   plugin.TerminalClass `json:"class"`
	Summary string               `json:"summary"`
	Block   plugin.BlockMeta     `json:"block"`
}

// blockHeadings are the admin UI's headings of the block families.
var blockHeadings = map[plugin.BlockFamily]plugin.Family{
	plugin.Block3270: plugin.FamilyIBM3270,
	plugin.Block5250: plugin.FamilyIBM5250,
}

// loadBlockProfiles reads the block types of file, if there is one.
// Each is a profile with an empty terminfo entry: no capability, no
// feature, no key.
func loadBlockProfiles(fsys fs.FS, file string) ([]*capProfile, error) {
	raw, err := fs.ReadFile(fsys, file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f blockFile
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&struct {
		Comment string `json:"_comment"`
		*blockFile
	}{blockFile: &f}); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	var out []*capProfile
	for _, t := range f.Types {
		name := strings.ToLower(t.Term)
		b := t.Block
		if b.Term == "" {
			b.Term = t.Term
		}
		if b.Term != strings.ToUpper(t.Term) || t.Term != strings.ToUpper(t.Term) {
			return nil, fmt.Errorf("%s: %s: the TERM is in upper case", file, t.Term)
		}
		p := &capProfile{
			entry:    &Entry{Names: []string{name}, Description: t.Summary, Bools: map[string]bool{}, Numbers: map[string]int{}, Strings: map[string]string{}},
			strs:     map[string]string{},
			features: map[screen.Feature]bool{},
			keys:     map[string]string{},
			device:   Device{Class: t.Class, Block: &b},
		}
		p.info = plugin.Info{Name: name, Summary: t.Summary, Specs: f.Specs[b.Family], Maturity: plugin.Experimental,
			Family: blockHeadings[b.Family], Terminal: &p.device}
		if err := p.info.Validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		if p.info.Family == "" {
			return nil, fmt.Errorf("%s: %s: no heading for block family %q", file, t.Term, b.Family)
		}
		out = append(out, p)
	}
	return out, nil
}

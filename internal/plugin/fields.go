package plugin

import (
	"encoding/json"
	"fmt"
)

// Field describes one option of an extension, so the admin UI can draw a
// form for it. Each extension keeps its fields in an options.json next to
// its code (texts are resources, not Go source) and passes them with
// MustFields in its Info; plugintest.CheckFields keeps that file and the
// options struct in step.
type Field struct {
	// Name is the JSON key in the extension's options.
	Name  string `json:"name"`
	Label string `json:"label"`
	// Type says how the field is edited:
	//   string, text (several lines), int, bool, choice (one of Choices),
	//   strings (a list of strings), account (the name of one of the
	//   server's accounts: the admin refuses another, and keeps the one
	//   named from being removed or renamed),
	//   terminal (a terminal type), json (a raw JSON value, for the
	//   rare structured option).
	Type    FieldType `json:"type"`
	Help    string    `json:"help,omitempty"`
	Choices []string  `json:"choices,omitempty"`
	// ChoicesFrom names a registry (a catalog kind, such as
	// "telnet option") whose names a strings field picks from.
	ChoicesFrom string `json:"choices_from,omitempty"`
	// Default is what the extension uses when the field is absent.
	Default any `json:"default,omitempty"`
	// Advanced fields are folded away in the form.
	Advanced bool `json:"advanced,omitempty"`
	// ShowIf shows the field only when another field has this value,
	// e.g. {"login": false}.
	ShowIf map[string]any `json:"show_if,omitempty"`
	// ChoiceInfo, for a choice field, says what each choice means: a
	// title and a line for every value of Choices, in its order. The
	// admin UI then shows the choices as cards, Help as a secondary line
	// under them.
	ChoiceInfo []ChoiceInfo `json:"choice_info,omitempty"`
}

// ChoiceInfo is one choice of a choice field as people read it.
type ChoiceInfo struct {
	// Value is the one of Choices it describes.
	Value string `json:"value"`
	// Title names it: "Anyone".
	Title string `json:"title"`
	// Help says, in a sentence, what it does.
	Help string `json:"help"`
}

// FieldType is how a field is edited.
type FieldType string

// The field types.
const (
	FieldString   FieldType = "string"
	FieldText     FieldType = "text"
	FieldInt      FieldType = "int"
	FieldBool     FieldType = "bool"
	FieldChoice   FieldType = "choice"
	FieldStrings  FieldType = "strings"
	FieldAccount  FieldType = "account"
	FieldTerminal FieldType = "terminal"
	FieldJSON     FieldType = "json"
)

// MustFields parses an options.json resource; it panics on a malformed
// file, which only a build with a broken resource can have.
func MustFields(src []byte) []Field {
	var fs []Field
	if err := json.Unmarshal(src, &fs); err != nil {
		panic(fmt.Sprintf("options.json: %v", err))
	}
	seen := map[string]bool{}
	for _, f := range fs {
		switch f.Type {
		case FieldString, FieldText, FieldInt, FieldBool, FieldStrings, FieldAccount, FieldTerminal, FieldJSON:
		case FieldChoice:
			if len(f.Choices) == 0 {
				panic(fmt.Sprintf("options.json: %s: choice without choices", f.Name))
			}
			if err := checkChoiceInfo(f); err != nil {
				panic(fmt.Sprintf("options.json: %s: %v", f.Name, err))
			}
		default:
			panic(fmt.Sprintf("options.json: %s: unknown type %q", f.Name, f.Type))
		}
		if len(f.ChoiceInfo) > 0 && f.Type != FieldChoice {
			panic(fmt.Sprintf("options.json: %s: choice_info on a %s field", f.Name, f.Type))
		}
		if f.Name == "" || f.Label == "" || seen[f.Name] {
			panic(fmt.Sprintf("options.json: field %q: missing name or label, or defined twice", f.Name))
		}
		seen[f.Name] = true
	}
	return fs
}

// checkChoiceInfo: none, or exactly one complete entry per choice, in the
// order of Choices.
func checkChoiceInfo(f Field) error {
	if len(f.ChoiceInfo) == 0 {
		return nil
	}
	if len(f.ChoiceInfo) != len(f.Choices) {
		return fmt.Errorf("choice_info has %d entries for %d choices", len(f.ChoiceInfo), len(f.Choices))
	}
	for i, c := range f.ChoiceInfo {
		if c.Value != f.Choices[i] {
			return fmt.Errorf("choice_info %d is %q, choice %d is %q", i, c.Value, i, f.Choices[i])
		}
		if c.Title == "" || c.Help == "" {
			return fmt.Errorf("choice %q without a title or a help", c.Value)
		}
	}
	return nil
}

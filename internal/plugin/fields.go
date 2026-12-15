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
	//   strings (a list of strings), account (an account name),
	//   terminal (a terminal type), json (a raw JSON value, for the
	//   rare structured option), secret (an account attribute stored
	//   hashed with package secret and never shown: set, replaced or
	//   cleared, as an account's password; AccountSpec).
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
	FieldSecret   FieldType = "secret"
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
		case FieldString, FieldText, FieldInt, FieldBool, FieldStrings, FieldAccount, FieldTerminal, FieldJSON, FieldSecret:
		case FieldChoice:
			if len(f.Choices) == 0 {
				panic(fmt.Sprintf("options.json: %s: choice without choices", f.Name))
			}
		default:
			panic(fmt.Sprintf("options.json: %s: unknown type %q", f.Name, f.Type))
		}
		if f.Name == "" || f.Label == "" || seen[f.Name] {
			panic(fmt.Sprintf("options.json: field %q: missing name or label, or defined twice", f.Name))
		}
		seen[f.Name] = true
	}
	return fs
}

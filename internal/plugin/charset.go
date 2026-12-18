package plugin

import "github.com/nebuloss/pipelette/internal/charset"

// CharsetMeta, for a character set (package charset), is how people and
// clients name it.
type CharsetMeta struct {
	// Name is the set's name as PuTTY lists it under Remote character
	// set (its LineCodePage setting): "ISO-8859-1", "CP850", "HP ROMAN8".
	Name string `json:"name"`
	// Title says what it is for: "Latin-1, Western Europe".
	Title string `json:"title"`
	// Group is the heading it is listed under (CharsetGroups).
	Group string `json:"group"`
	// UTF8 is set for UTF-8; every other set is one byte per character.
	UTF8 bool `json:"utf8,omitempty"`
}

// CharsetGroup is a heading of the character set list, for the admin UI.
type CharsetGroup struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Charsets are the character sets a server can send (a listener's or an
// account's "charset"), in the catalog as kind "charset".
var Charsets = NewRegistry[*charset.Set]("charset")

// CharsetGroups are the headings of the character sets, in display order.
var CharsetGroups []CharsetGroup

func init() {
	for _, g := range charset.Groups() {
		CharsetGroups = append(CharsetGroups, CharsetGroup{ID: g.ID, Title: g.Title})
	}
	for _, s := range charset.All() {
		Charsets.Register(Info{
			Name:     s.ID,
			Summary:  s.Name + ": " + s.Title,
			Specs:    []Spec{{ID: s.Spec.ID, Title: s.Spec.Title, URL: s.Spec.URL}},
			Maturity: Stable,
			Aliases:  s.Aliases,
			Charset:  &CharsetMeta{Name: s.Name, Title: s.Title, Group: s.Group, UTF8: s.UTF8()},
		}, s)
	}
	AddLister(Charsets)
}

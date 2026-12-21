package plugin

import "fmt"

// Family is the maker or lineage of a terminal type, as the admin UI
// lists terminal types under a heading. The set is fixed: a new terminal
// type joins one of these, "other" when none fits.
type Family string

const (
	FamilyDEC     Family = "dec"
	FamilyPC      Family = "pc"
	FamilyWyse    Family = "wyse"
	FamilyHP      Family = "hp"
	FamilyIBM     Family = "ibm"
	FamilyIBM3270 Family = "ibm3270"
	FamilyIBM5250 Family = "ibm5250"
	FamilyDG      Family = "dg"
	FamilyUnisys  Family = "unisys"
	FamilyBull    Family = "bull"
	FamilySiemens Family = "siemens"
	FamilyStratus Family = "stratus"
	FamilyICL     Family = "icl"
	FamilyWang    Family = "wang"
	FamilyOther   Family = "other"
)

// FamilyInfo is a family with its heading, for the admin UI.
type FamilyInfo struct {
	ID      Family `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

// TerminalFamilies are the families in the order the admin UI shows them:
// the ANSI lineage most clients speak first, then the makers' own.
var TerminalFamilies = []FamilyInfo{
	{FamilyDEC, "DEC and ANSI", "the VT series and the ECMA-48 sequences they set"},
	{FamilyPC, "xterm and PC consoles", "terminal emulators and Unix PC consoles, ANSI with extensions"},
	{FamilyWyse, "Wyse, TeleVideo and compatibles", "ASCII terminals with escape-letter sequences and their clones"},
	{FamilyHP, "HP", "display terminals of the HP 3000 and HP 9000"},
	{FamilyIBM, "IBM", "IBM ASCII display stations"},
	{FamilyIBM3270, "IBM 3270", "block-mode displays and printers of the IBM mainframes"},
	{FamilyIBM5250, "IBM 5250", "block-mode displays and printers of the IBM i (AS/400)"},
	{FamilyDG, "Data General", "the DASHER series"},
	{FamilyUnisys, "Unisys and Burroughs", "the T27 and TD830 lineage"},
	{FamilyBull, "Bull", "the VIP series of the GCOS systems"},
	{FamilySiemens, "Siemens", "Siemens Nixdorf display terminals"},
	{FamilyStratus, "Stratus", "terminals of the Stratus VOS systems"},
	{FamilyICL, "ICL", "the ICL 7500 series"},
	{FamilyWang, "Wang", "terminals of the Wang VS systems"},
	{FamilyOther, "Other makers", "terminals of minicomputer makers not listed above"},
}

func (f Family) valid() bool {
	for _, i := range TerminalFamilies {
		if i.ID == f {
			return true
		}
	}
	return false
}

// ValidateFamily checks a terminal type's family is one of the set.
func ValidateFamily(f Family) error {
	if !f.valid() {
		return fmt.Errorf("unknown terminal family %q", f)
	}
	return nil
}

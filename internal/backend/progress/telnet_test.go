package progress_test

import (
	"encoding/json"
	"testing"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/term/vtscreen"
)

func dial(t *testing.T, termName, opts string) *plugintest.Conn {
	t.Helper()
	return dialSet(t, termName, "", opts)
}

// dialSet is dial on a server whose character set is cs.
func dialSet(t *testing.T, termName, cs, opts string) *plugintest.Conn {
	t.Helper()
	l := model.Listener{
		Proto: "telnet", Backend: "progress", Term: termName, Charset: cs,
		Options: json.RawMessage(`{"offer":[],"login":false,"account":"test"}`),
	}
	if opts != "" {
		l.BackendOptions = json.RawMessage(opts)
	}
	addr := plugintest.Start(t, l)["telnet"]
	c := plugintest.Dial(t, addr)
	// The checks read the screen: the application sends only the cells
	// that change.
	c.Emulate(vtscreen.Options{Telnet: true, Charset: cs})
	return c
}

// xterm, as PuTTY in its default function key mode sends them: F1 GO
// (ESC [ 11 ~), F4 END-ERROR (ESC [ 14 ~). The lot form: formats,
// refused characters, a cross-field validation, GO saving, END-ERROR.
func TestLotFormOnXterm(t *testing.T) {
	c := dial(t, "xterm", "")
	c.ExpectScreen("Menu principal")
	c.ExpectScreen("RETURN ou F1 : lancer ; F4 : quitter.")
	c.Send("\x1b[11~") // F1: GO runs the item chosen (the first)
	c.ExpectScreen("Menu principal > Fiche lot")
	c.ExpectScreen("Numéro du lot de fabrication")
	c.ExpectScreen("F1 : enregistrer ; F2 : aide ; F4 : abandonner, retour au menu.")
	c.Send("l26a\t")
	c.ExpectScreen("L26A")
	c.ExpectScreen("Libellé du produit")
	c.Send("Crème brûlée\t")
	c.Send("x")
	c.ExpectScreen("** Caractère « x » refusé dans Quantité.")
	c.Send("1234\t")
	c.ExpectScreen("  1.234")
	c.Send("-12,5\t")
	c.ExpectScreen(" -12,50")
	c.Send("01122026\t")
	c.ExpectScreen("01/12/2026")
	c.Send("30112026\t")
	c.Send("o")
	c.Send("\x1b[11~") // GO
	c.ExpectScreen("** DLC doit être postérieure à : Fabriqué le.")
	c.Send("01012027")
	c.Send("\x1b[11~")
	c.ExpectScreen("Lot L26A enregistré.")
	// A fresh record: END-ERROR with nothing typed leaves.
	c.Send("\x1b[14~")
	c.ExpectScreen("Menu principal")
	// Typed then END-ERROR: undone (ERROR), then END-ERROR leaves.
	c.Send("\r")
	c.ExpectScreen("Fiche lot")
	c.Send("ABC")
	c.Send("\x1b[14~")
	c.ExpectScreen("Saisie annulée (UNDO)")
	c.Send("\x05") // CTRL-E, END-ERROR too
	c.ExpectScreen("Menu principal")
	// END-ERROR on the menu asks; Oui (its initial) ends the session.
	c.Send("\x1b[14~")
	c.ExpectScreen("Voulez-vous quitter l'application ?")
	c.ExpectScreen("< Non >")
	c.Send("o")
	c.ExpectClosed()
}

// vt220: F1-F5 send nothing on a VT220, so PROTERMCAP binds PF1 GO, PF4
// END-ERROR, F11 as the ESC key. PuTTY's ESC[n~ F1 is no key function.
func TestKeysOnVT220(t *testing.T) {
	c := dial(t, "vt220", "")
	c.ExpectScreen("RETURN ou PF1 : lancer ; PF4 : quitter.")
	c.Send("6")
	c.ExpectScreen("Inspecteur des touches")
	c.ExpectScreen("vt220 > vt220v7kf > v7kf")
	c.ExpectScreen("GO : PF1, DO, CTRL-X")
	c.Send("\x1b[11~")
	c.ExpectScreen("1b 5b 31 31 7e")
	c.ExpectScreen("(aucune fonction)")
	c.Send("\x1bOP")
	c.ExpectScreen("1b 4f 50")
	c.ExpectScreen("GO")
	c.Send("\x1b[3~")
	c.ExpectScreen("REMOVE")
	c.ExpectScreen("DELETE-LINE")
	c.Send("\x1b[23~")
	c.ExpectScreen("en attente de la touche suivante")
	c.Send("?")
	c.ExpectScreen("ESC-?")
	c.ExpectScreen("HELP")
	c.Send("\x03")
	c.ExpectScreen("STOP")
	c.ExpectScreen("stty intr")
	c.Send("\x1bOS")
	c.ExpectScreen("Appuyez encore sur PF4 pour terminer.")
	c.Send("\x1bOS")
	c.ExpectScreen("Menu principal")
	// HELP in a form: F11 ? on a vt220.
	c.Send("1")
	c.ExpectScreen("Fiche lot")
	c.Send("\x1b[23~?")
	c.ExpectScreen(" Aide ")
	c.ExpectScreen("Format x(10) (character)")
	c.ExpectScreen("PF1 : enregistrer   PF4 : abandonner")
	c.Send("\r")
	c.ExpectScreen("Numéro du lot")
	// STOP (CTRL-C) goes back to the main menu.
	c.Send("A\x03")
	c.ExpectScreen("** STOP (CTRL-C) : transaction annulée")
}

// The stock browse: first-letter search (accents folded), PAGE-DOWN,
// the detail in an alert box.
func TestStockBrowse(t *testing.T) {
	c := dial(t, "xterm", "")
	c.ExpectScreen("Menu principal")
	c.Send("3")
	c.ExpectScreen("Stock des produits finis")
	c.ExpectScreen("Désignation")
	c.ExpectScreen("Pâté de campagne")
	c.ExpectScreen("F4 : retour au menu.") // the status line, sent last
	c.Send("b")
	if r, col := c.ExpectScreen("Bœuf bourguignon"); !c.Screen().At(r, col).Reverse {
		t.Errorf("the row found is not highlighted:\n%s", c.Screen())
	}
	c.Send("e")
	c.ExpectScreen("Écrasé de pommes de terre")
	c.Send("\r")
	c.ExpectScreen("En stock : 670 bocal à 3,10 €")
	c.Send("\r")
	c.Send("\x1b[6~") // PAGE-DOWN
	c.ExpectScreen("Foie gras de canard entier")
	c.Send("z")
	c.ExpectScreen("** Aucune ligne ne commence par « z ».")
	c.Send("\x1b[14~")
	c.ExpectScreen("Menu principal")
}

// Alert boxes: OK, then Oui/Non answered with its initial.
func TestAlerts(t *testing.T) {
	c := dial(t, "xterm", "")
	c.ExpectScreen("Menu principal")
	c.Send("5")
	c.ExpectScreen("Boîtes d'alerte")
	c.Send("\r")
	c.ExpectScreen(" Message ")
	c.ExpectScreen("La production du jour est clôturée.")
	c.ExpectScreen("< OK >")
	c.Send("\r")
	c.ExpectScreen("Bouton choisi : OK (bouton 1).")
	c.Send("\r")
	c.ExpectScreen(" Question ")
	c.Send("\x1b[C\r") // CURSOR-RIGHT to Non, RETURN
	c.ExpectScreen("Bouton choisi : Non (bouton 2).")
	c.Send("\r")
	c.ExpectScreen(" Avertissement ")
	c.Send("\x1b[14~") // END-ERROR: the last button
	c.ExpectScreen("Bouton choisi : Annuler (bouton 3).")
}

// The order entry: a product looked up in the stock, a confirmation.
func TestOrder(t *testing.T) {
	c := dial(t, "xterm", "")
	c.ExpectScreen("Menu principal")
	c.Send("2")
	c.ExpectScreen("Saisie de commande")
	c.Send("42\tÉpicerie Fine\t24122026\tzz\t12\t")
	c.Send("\x18") // CTRL-X: GO
	c.ExpectScreen("** Code produit : ZZ n'existe pas dans le stock.")
	c.Send("\x1b[19~") // F8: CLEAR the product, where the error left the cursor
	c.Send("boe01\x1b[11~")
	c.ExpectScreen("Valider la commande n° 1001 ?")
	c.ExpectScreen("12 colis de « Bœuf bourguignon »")
	c.ExpectScreen("livrés le 24/12/2026")
	c.Send("o")
	c.ExpectScreen("Commande n° 1001 enregistrée.")
}

// The message area: two lines, the newest at the bottom.
func TestMessages(t *testing.T) {
	c := dial(t, "xterm", "")
	c.ExpectScreen("Menu principal")
	c.Send("4")
	c.ExpectScreen("Zone de messages")
	c.Send("\r\r\r")
	c.ExpectScreen("Message 3 : accents é è ê à ç ô û ï œ Œ « guillemets » et l'euro €.")
	c.Send("\r")
	c.Expect("\a")
	c.Send("\r\r")
	c.ExpectScreen("Appuyez sur la barre d'espacement pour continuer.")
	c.Send(" ")
	c.ExpectScreen("RETURN ou F1 : message suivant")
}

// ISO 8859-15 and 8859-1, the server's character set: the bytes sent,
// € and œ where the set has them; an 8-bit key typed comes back as its
// character. ASCII frames.
func TestCharsets(t *testing.T) {
	c := dialSet(t, "vt220", "iso-8859-15", `{"line_drawing":"ascii"}`)
	c.ExpectScreen("Conserverie du Val d'Orée")
	c.ExpectScreen("+--")
	c.Send("8")
	c.ExpectScreen("€") // 0xa4 in ISO 8859-15
	c.ExpectScreen(": e9 a4")
	c.Send("\x1bOS")
	c.Send("1")
	c.Send("\t\xe9\xbd") // é œ typed in ISO 8859-15
	c.ExpectScreen("éœ")

	c = dialSet(t, "vt220", "iso-8859-1", "")
	c.ExpectScreen("Menu principal")
	c.ExpectScreen("──") // the frames in DEC line drawing (ESC ( 0, q)
	c.Send("8")
	c.ExpectScreen("affichés « ? » : U+0153 U+0178 U+0152 U+20AC") // œ Ÿ Œ €
	c.ExpectScreen(": e9 3f")
}

// Going back: BACKSPACE leaves a page or a browse, RETURN leaves a page
// with nothing else to do; arrows then RETURN still run a choice.
func TestNavigation(t *testing.T) {
	c := dial(t, "xterm", "")
	c.ExpectScreen("Numéro, ou flèches puis RETURN ou F1 : lancer ; F4 : quitter.")
	c.Send("8")
	c.ExpectScreen("RETURN ou F4 : retour au menu.")
	c.Send("\r")
	c.ExpectScreen("Menu principal")
	c.Send("3")
	c.ExpectScreen("Stock des produits finis")
	c.ExpectScreen("F4 : retour au menu.")
	c.Send("\x7f") // BACKSPACE (PuTTY's default ^?)
	c.ExpectScreen("Menu principal")
	c.Send("7")
	c.ExpectScreen("RETURN ou F4 : retour au menu.")
	c.Send("\r")
	c.ExpectScreen("Menu principal")
	// The selection moved to 7: two down is 0, Quitter.
	c.Send("\x1b[B\x1b[B\r")
	c.ExpectScreen("Voulez-vous quitter l'application ?")
}

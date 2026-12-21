# Conformance: progress

Implements: a **Progress OpenEdge-style character application**, to
test terminal emulators the way an application written for the
Progress character client (CHUI) on UNIX uses them. It is not Progress
and runs no ABL: the screens, the company and its data are pipelette's
own, in French. What it reproduces is the client's behaviour at the
terminal, as these sources describe it:

- **PROTERMCAP** as Progress shipped it: the annotated copy at
  <https://gist.github.com/cverbiest/67956f3593acc91fef74a26fc48a7baf>
  (entries `v7kf`, `V1|vt100`, `xterm`, `V2|vt220`, `vt220v7kf`,
  `linux`; line numbers of its raw text are in `res/keys.json`).
- docs.progress.com, *Managing ABL Applications*: "Use key function
  syntax", "Vermont Views key function capabilities", "Functional
  listing of terminal capabilities", "UNIX stty control functions".
- docs.progress.com, *Programming Interfaces*: "Key functions" (the
  UNIX column of the key function table), "Status messages".
- *ABL Reference*: STATUS statement (default status texts), MESSAGE
  statement (message area, VIEW-AS ALERT-BOX alert types and button
  sets).
- Golden Code's P2J notes on the Progress character screen
  (<https://proj.goldencode.com/projects/p2j/wiki/Chapter_31_Terminal_Management>):
  the two-line message area, the status line shared with the "Insert"
  indicator, COLOR MESSAGES as reverse video.
- PuTTY's `terminal.c` (`format_function_key`,
  `format_small_keypad_key`, `format_numeric_keypad_key`) for what
  each function key mode sends.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

## Key functions (PROTERMCAP)

| Source | Behaviour | Status | Test |
|---|---|---|---|
| PROTERMCAP header | `KEY-FUNCTION(LABEL)=sequence:` binds a key label to a key function; `(LABEL)=sequence:` a label alone | done | `TestSequences` |
| PROTERMCAP header | a key function bound more than once: the FIRST label is taken (KBLABEL), every sequence is an alternate | done | `TestLabels` |
| PROTERMCAP, tc= | an entry continues with its tc= entry: xterm > vt100 > v7kf, vt220 > vt220v7kf > v7kf, linux > v7kf | done | `TestLabels` |
| v7kf | the version 7 bindings: GO CTRL-X, END-ERROR CTRL-E, HELP ESC-?, RECALL CTRL-R, CLEAR CTRL-Z, INSERT-MODE CTRL-T, GET ESC-O, PUT ESC-S, BACK-TAB CTRL-U, CURSOR-* CTRL-K/J/O/L... | done | `TestSequences`, `TestOrder` |
| xterm entry | F1 GO ... F12 PASTE as `\E[11~`..`\E[24~`, INS, DELETE, PAGE-UP/DOWN, HOME `\E[1~`, END `\E[8~` | done | `TestLotFormOnXterm` |
| vt220 entry | F1-F5 not available, PF1 GO, PF2 HELP, PF3 ENTER-MENUBAR, PF4 END-ERROR; F11 is the ESC key (`\E[23~` prefix); DO, HELP-KEY, REMOVE (DELETE-LINE), PREV/NEXT-SCRN | done | `TestKeysOnVT220` |
| vt100 entry | PF1-PF4; its F1-F12 sequences lack the final `~` (`\E[11`), kept as the file has them | done | `TestSequences` |
| linux entry | F1-F5 as `\E[[A`..`\E[[E` | done | `TestSequences` |
| Vermont Views capabilities | `ku kd kl kr` (cursor keys) and `bc` (backspace) are OpenEdge's too: CURSOR-UP... and BACKSPACE | done | `TestSequences` |
| Vermont Views capabilities | `kh EN PU PD ki DL ESC bt fk0-fk9 Ak*` serve the HyperHelp viewer only | n/a: left out | |
| ESC-prefixed labels | an ESC (F11 on a vt220) waits for the next key; a sequence that completes nothing comes out as its keys | done | `TestPrefixes`, `FuzzKeys` |
| UNIX stty control functions | the stty INTR, QUIT and EOF characters give STOP, ABORT and UNIX-END, over the file's bindings (CTRL-D is UNIX-END, not DELETE-LINE) | done | `TestStty` |
| Key functions table | STOP (CTRL-C) undoes and returns to the startup procedure: the main menu | done | `TestKeysOnVT220` |
| ABORT | shown by the inspector; it does nothing else | refused: what ABORT does to a session is not in the sources read | |
| Key label check | every label an entry binds is a key the terminal types it serves have, except the VT220 Help and Do keys (not in ncurses' entry) and the F11, F12, Home, End a VT100 lacks | done | `TestLabelsExistOnTerminals` |

## Screen

| Source | Behaviour | Status | Test |
|---|---|---|---|
| Functional listing | COLOR 1 INPUT is us/ue (underline): fill-in fields are underlined; reverse video where the terminal has no underline | done | `TestLotFormOnXterm` |
| Functional listing | COLOR 2 MESSAGES is so/se (reverse): messages, frame titles, the highlighted choice and browse row | done | `TestStockBrowse` |
| Functional listing | frames drawn with G1-G4, GH, GV between GS and GE: here the terminal profile's alternate character set; ASCII `+ - |` without one or by option; Unicode box drawing by option | done | `TestCharsets` |
| P2J, MESSAGE | the message area: two lines above the status line; a new message is written on the lower line, the older moves up | done | `TestMessages` |
| P2J | the status line shares the last row with the "Insert" indicator, shown while editing in insert mode | done | `TestConventionsAndForcedTable` |
| STATUS statement | "Enter data or press end-error to end", with KBLABEL("END-ERROR"): in French, "Entrez les données ou appuyez sur F4 pour terminer." (PF4 on a vt220) | done | (shown for fields without help) |
| STATUS statement | PAUSE: "Press space bar to continue." until a key | done | `TestMessages` |
| Status messages | a field's HELP text replaces the status text while it has focus | done | `TestLotFormOnXterm` |
| MESSAGE statement | VIEW-AS ALERT-BOX, alert types MESSAGE, QUESTION, INFORMATION, ERROR, WARNING; buttons OK, YES-NO, YES-NO-CANCEL, OK-CANCEL, RETRY-CANCEL | done | `TestAlerts` |
| session size | the screen is laid out for the session's size; a resize redraws | done | `TestResize` |
| screen updates | a key sends only the cells that change (`term/canvas`): moving a highlight rewrites two rows, nothing blinks | done | `TestOnlyChangesAreSent` (canvas), the telnet tests read the screen |

## Data entry

| Source | Behaviour | Status | Test |
|---|---|---|---|
| FORMAT phrase | `x(n)`, `>>>,>>9`, `->>,>>9.99`, `99/99/9999`, `99/99/99`, `oui/non` | done | `TestNumberDisplay`, `TestDates`, `TestLogicalAndCharacter` |
| -E, -d, -yy | European numbers (1.234,56), day-month-year dates, two-digit years from 1950 | done | `TestNumberParse`, `TestConventionsAndForcedTable` |
| numeric fields | a character no number has is refused as typed, with a message | done | `TestLotFormOnXterm` |
| GO | validates the frame (formats, mandatory fields, a date after another, a code that must exist) and saves | done | `TestLotFormOnXterm`, `TestOrder` |
| END-ERROR | after input in the frame: ERROR, the block undone and retried; without input: ENDKEY, the frame left | done | `TestLotFormOnXterm` |
| CLEAR, RECALL, INSERT-MODE, BACKSPACE, DELETE-CHARACTER, HOME, END, TAB, BACK-TAB, CURSOR-* | edit the field | done | `TestOrder` |
| HELP | the application's help (applhelp.p's place): a box with the field's label, format and help | done | `TestKeysOnVT220` |
| -cpstream | the code page sent and read: UTF-8, ISO 8859-1, ISO 8859-15 | done | `TestCharsets` |

## Deviations

- The PROTERMCAP entry's `is`, `ks`/`ke` strings are not sent: drawing
  goes through pipelette's terminfo profiles, like every other
  emulation. The keys are still those of the PROTERMCAP entry, and only
  those: the cursor keys in application mode (`\EOA`) are no CURSOR-UP
  on these entries, as with Progress; an emulator left in that mode
  shows it in the inspector.
- Numeric fields are edited as text, left aligned, and laid out in their
  format when the cursor leaves them.
- A logical field takes the first letter of a label for that label.
- RETURN in the last field of a frame is GO, as data entry screens
  usually behave; not checked against the sources read.
- Navigation is the application's own, not Progress's: a menu choice's
  number runs it; BACKSPACE, as well as END-ERROR, leaves a page or a
  browse; RETURN leaves a page or a browse that has nothing to choose;
  the header shows "Menu principal > screen" when the row has room; a
  form opens with its keys (GO, HELP, END-ERROR) in the message area,
  the status line keeping the STATUS default. A lone ESC is not a back
  key: it is the start of ESC chords (ESC-?, ESC-<, ESC ESC [A...) in
  every PROTERMCAP entry here, and waits for the next key as Progress
  does.
- The client's messages ("** ...") are in pipelette's French wording,
  without Progress message numbers: they are not Progress's texts.
- Buttons are drawn `< Oui >`, the focused one in reverse video; the
  sources read do not show how the character client draws them.
- ENTER-MENUBAR, GET, PUT, CUT, COPY, PASTE, FIND and the editor's key
  functions are recognised (the inspector names them) but do nothing in
  the application: it has no menu bar, no files and no editor.

## Interoperability notes

PuTTY's function key modes (Terminal > Keyboard), from `terminal.c`:

| Mode | F1-F4 | F5-F12 | Matches |
|---|---|---|---|
| ESC[n~ (default) | `\E[11~`..`\E[14~` | `\E[15~`..`\E[24~` | the xterm entry, completely; nothing for F1-F5 on vt220 |
| Linux | `\E[[A`..`\E[[D` (F5 `\E[[E`) | `\E[17~`.. | the linux entry |
| Xterm R6 | `\EOP`..`\EOS` | `\E[15~`.. | PF1-PF4: vt220 (F1 GO, F4 END-ERROR) and xterm through vt100 |
| VT400 | as ESC[n~ | as ESC[n~ | as ESC[n~; the editing keys in VT220 order (Home `\E[2~`, Insert `\E[1~`, Delete `\E[4~`, End `\E[5~`, PgUp `\E[3~`, PgDn `\E[6~`) |
| VT100+ | `\EOP`..`\EOS` | `\EOT`..`\EO[` | PF1-PF4 only |
| SCO | `\E[M`.. | | none |

PuTTY's End key sends `\E[4~`; the xterm entry's END is `\E[8~`. Its
Delete key sends `\E[3~`: DELETE-CHARACTER on xterm, DELETE-LINE
(REMOVE) on vt220. Its Backspace sends `^?` by default (BACKSPACE on
every entry, through `bc` or vt100's `BACKSPACE(BACKSPACE)=^?`) or `^H`
(BACKSPACE through v7kf's CTRL-H).

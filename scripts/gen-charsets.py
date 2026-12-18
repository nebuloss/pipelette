#!/usr/bin/env python3
"""Generate internal/charset/res/sets/*.txt from published mapping tables.

Usage: scripts/gen-charsets.py SRC_DIR OUT_DIR

SRC_DIR holds the files, downloaded unchanged (see
internal/charset/res/README.md for where each comes from):

  Unicode Consortium, https://www.unicode.org/Public/MAPPINGS/
    ISO8859/8859-N.TXT                -> 8859-N.TXT
    VENDORS/MICSFT/PC/CP437.TXT ...   -> CP437.TXT, CP850.TXT, CP852.TXT, CP866.TXT
    VENDORS/MICSFT/WINDOWS/CP125N.TXT -> CP1250.TXT ... CP1258.TXT
    VENDORS/MISC/KOI8-R.TXT, KOI8-U.TXT
    VENDORS/APPLE/ROMAN.TXT
  glibc localedata/charmaps (sets the Unicode Consortium has no file for)
    HP-ROMAN8 -> glibc-HP-ROMAN8.txt
    DEC-MCS   -> glibc-DEC-MCS.txt
    VISCII    -> glibc-VISCII.txt

Each output file has the Unicode Consortium's "Format A": one line per
byte, "0xBB<TAB>0xUUUU<TAB># NAME". Bytes 0x00-0x7F are written only
where they differ from ASCII; undefined bytes are left out.
"""
import os
import re
import sys

# id -> (source file, kind, citation)
SETS = {
    "iso-8859-1": ("8859-1.TXT", "unicode", "ISO8859/8859-1.TXT"),
    "iso-8859-2": ("8859-2.TXT", "unicode", "ISO8859/8859-2.TXT"),
    "iso-8859-3": ("8859-3.TXT", "unicode", "ISO8859/8859-3.TXT"),
    "iso-8859-4": ("8859-4.TXT", "unicode", "ISO8859/8859-4.TXT"),
    "iso-8859-5": ("8859-5.TXT", "unicode", "ISO8859/8859-5.TXT"),
    "iso-8859-6": ("8859-6.TXT", "unicode", "ISO8859/8859-6.TXT"),
    "iso-8859-7": ("8859-7.TXT", "unicode", "ISO8859/8859-7.TXT"),
    "iso-8859-8": ("8859-8.TXT", "unicode", "ISO8859/8859-8.TXT"),
    "iso-8859-9": ("8859-9.TXT", "unicode", "ISO8859/8859-9.TXT"),
    "iso-8859-10": ("8859-10.TXT", "unicode", "ISO8859/8859-10.TXT"),
    "iso-8859-11": ("8859-11.TXT", "unicode", "ISO8859/8859-11.TXT"),
    "iso-8859-13": ("8859-13.TXT", "unicode", "ISO8859/8859-13.TXT"),
    "iso-8859-14": ("8859-14.TXT", "unicode", "ISO8859/8859-14.TXT"),
    "iso-8859-15": ("8859-15.TXT", "unicode", "ISO8859/8859-15.TXT"),
    "iso-8859-16": ("8859-16.TXT", "unicode", "ISO8859/8859-16.TXT"),
    "cp437": ("CP437.TXT", "unicode", "VENDORS/MICSFT/PC/CP437.TXT"),
    "cp850": ("CP850.TXT", "unicode", "VENDORS/MICSFT/PC/CP850.TXT"),
    "cp852": ("CP852.TXT", "unicode", "VENDORS/MICSFT/PC/CP852.TXT"),
    "cp866": ("CP866.TXT", "unicode", "VENDORS/MICSFT/PC/CP866.TXT"),
    "cp1250": ("CP1250.TXT", "unicode", "VENDORS/MICSFT/WINDOWS/CP1250.TXT"),
    "cp1251": ("CP1251.TXT", "unicode", "VENDORS/MICSFT/WINDOWS/CP1251.TXT"),
    "cp1252": ("CP1252.TXT", "unicode", "VENDORS/MICSFT/WINDOWS/CP1252.TXT"),
    "cp1253": ("CP1253.TXT", "unicode", "VENDORS/MICSFT/WINDOWS/CP1253.TXT"),
    "cp1254": ("CP1254.TXT", "unicode", "VENDORS/MICSFT/WINDOWS/CP1254.TXT"),
    "cp1255": ("CP1255.TXT", "unicode", "VENDORS/MICSFT/WINDOWS/CP1255.TXT"),
    "cp1256": ("CP1256.TXT", "unicode", "VENDORS/MICSFT/WINDOWS/CP1256.TXT"),
    "cp1257": ("CP1257.TXT", "unicode", "VENDORS/MICSFT/WINDOWS/CP1257.TXT"),
    "cp1258": ("CP1258.TXT", "unicode", "VENDORS/MICSFT/WINDOWS/CP1258.TXT"),
    "koi8-r": ("KOI8-R.TXT", "unicode", "VENDORS/MISC/KOI8-R.TXT"),
    "koi8-u": ("KOI8-U.TXT", "unicode", "VENDORS/MISC/KOI8-U.TXT"),
    "mac-roman": ("ROMAN.TXT", "unicode", "VENDORS/APPLE/ROMAN.TXT"),
    "hp-roman8": ("glibc-HP-ROMAN8.txt", "glibc", "localedata/charmaps/HP-ROMAN8"),
    "dec-mcs": ("glibc-DEC-MCS.txt", "glibc", "localedata/charmaps/DEC-MCS"),
    "viscii": ("glibc-VISCII.txt", "glibc", "localedata/charmaps/VISCII"),
}

UNICODE_LINE = re.compile(r"^0x([0-9A-Fa-f]{2})\s+0x([0-9A-Fa-f]{4,6})\s*#\s*(.*)$")
GLIBC_LINE = re.compile(r"^<U([0-9A-Fa-f]{4,6})>\s+/x([0-9A-Fa-f]{2})\s+(.*)$")


def read(path, kind):
    """Returns {byte: (code point, name)}."""
    table = {}
    in_map = kind != "glibc"
    with open(path, encoding="latin-1") as f:
        for line in f:
            line = line.rstrip("\r\n")
            if kind == "glibc":
                if line.startswith("CHARMAP"):
                    in_map = True
                    continue
                if line.startswith("END CHARMAP"):
                    break
                if not in_map:
                    continue
                m = GLIBC_LINE.match(line)
                if not m:
                    continue
                cp, b, name = int(m.group(1), 16), int(m.group(2), 16), m.group(3).strip()
            else:
                m = UNICODE_LINE.match(line)
                if not m:
                    continue
                b, cp, name = int(m.group(1), 16), int(m.group(2), 16), m.group(3).strip()
                # Apple's file adds notes after the name in a second
                # comment column; keep the name.
                name = re.split(r"\s{2,}|\t|#", name)[0].strip()
            if b in table:
                continue  # the first mapping is the round-trip one
            table[b] = (cp, name.upper())
    return table


def main():
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    src, out = sys.argv[1], sys.argv[2]
    os.makedirs(out, exist_ok=True)
    for sid, (fname, kind, cite) in sorted(SETS.items()):
        table = read(os.path.join(src, fname), kind)
        origin = ("Unicode Consortium, https://www.unicode.org/Public/MAPPINGS/" + cite
                  if kind == "unicode" else "glibc, " + cite)
        with open(os.path.join(out, sid + ".txt"), "w", encoding="utf-8", newline="\n") as f:
            f.write("# %s: bytes to Unicode, from %s\n" % (sid, origin))
            f.write("# Generated by scripts/gen-charsets.py; do not edit.\n")
            f.write("# Format A: byte, code point, name. ASCII bytes only where they differ.\n")
            for b in range(256):
                if b not in table:
                    continue
                cp, name = table[b]
                if b < 0x80 and cp == b:
                    continue
                f.write("0x%02X\t0x%04X\t# %s\n" % (b, cp, name))


if __name__ == "__main__":
    main()

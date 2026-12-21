#!/bin/sh
# Generate internal/ibm/ebcdic/res/cpNNN.txt, the EBCDIC code pages, from
# glibc's iconv converters (IBMnnn), one byte at a time.
#
#   scripts/gen-ebcdic.sh OUT_DIR
#
# Run it where glibc's iconv has the IBM converters (dev-build); the
# files are data and are committed. Each holds 16 rows: row N is EBCDIC
# 0xN0 to 0xNF as Unicode code points in hex, the format ebcdic.go reads.
set -eu
out=${1:?usage: gen-ebcdic.sh OUT_DIR}

# name|title: the code pages, and what each is for.
pages='037|US, Canada, Netherlands, Portugal, Brazil
273|Germany, Austria
277|Denmark, Norway
278|Finland, Sweden
280|Italy
284|Spain, Latin America
285|United Kingdom
297|France
500|International (Belgium, Switzerland)
871|Iceland
1047|Latin-1 open systems (z/OS UNIX)
1140|US, Canada, with the euro (037)
1141|Germany, Austria, with the euro (273)
1142|Denmark, Norway, with the euro (277)
1143|Finland, Sweden, with the euro (278)
1144|Italy, with the euro (280)
1145|Spain, Latin America, with the euro (284)
1146|United Kingdom, with the euro (285)
1147|France, with the euro (297)
1148|International, with the euro (500)
1149|Iceland, with the euro (871)'

echo "$pages" | while IFS='|' read -r n title; do
	f="$out/cp$n.txt"
	{
		echo "# IBM code page $n (EBCDIC, $title), from glibc iconv IBM$n:"
		echo "# row N holds EBCDIC 0xN0 to 0xNF, as Unicode code points in hex."
		hi=0
		while [ $hi -lt 16 ]; do
			lo=0
			line=
			while [ $lo -lt 16 ]; do
				b=$((hi * 16 + lo))
				cp=$(printf "\\$(printf '%03o' $b)" | iconv -f "IBM$n" -t UTF-32BE 2>/dev/null | od -An -tx1 | tr -d ' \n')
				[ -n "$cp" ] || { echo "IBM$n: byte $b has no mapping" >&2; exit 1; }
				line="$line $(printf '%04X' "0x$cp")"
				lo=$((lo + 1))
			done
			echo "${line# }"
			hi=$((hi + 1))
		done
	} > "$f"
done

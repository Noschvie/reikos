#!/bin/sh
# SPDX-FileCopyrightText: 2027 Noschvie
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

# Sammelt die Lizenztexte von Go, der Schrift und allen Go-Modulen, die im Programm stecken.
# Aufruf: sh licenses.sh <zielordner>. Bricht ab, wenn ein Modul keinen Lizenztext enthält.
set -eu
ziel=${1:?Zielordner fehlt}
mkdir -p "$ziel/go" "$ziel/geist"
cp "$(go env GOROOT)/LICENSE" "$ziel/go/"
cp internal/web/static/GEIST-LICENSE.txt "$ziel/geist/"

module=$(go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/reikos)
echo "$module" | sort -u | while read -r pfad ordner; do
	[ -n "$pfad" ] || continue
	texte=$(cd "$ordner" && find . -type f \( -iname 'license*' -o -iname 'licence*' -o -iname 'copying*' -o -iname 'notice*' -o -iname 'patents*' \) ! -name '*.go' ! -path '*/testdata/*')
	[ -n "$texte" ] || { echo "Kein Lizenztext: $pfad" >&2; exit 1; }
	echo "$texte" | while read -r datei; do
		mkdir -p "$ziel/$pfad/$(dirname "$datei")"
		cp "$ordner/$datei" "$ziel/$pfad/$datei"
	done
done
chmod -R a+rX "$ziel"

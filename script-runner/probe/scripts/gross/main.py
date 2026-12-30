"""Größter Lauf: zwei Werkzeugantworten an der Grenze, dann volle Ausgabe."""

import json
import sys

import januaport

eingabe = januaport.input
gelesen = 0
for _ in range(2):
    gelesen += len(januaport.call("gross_antwort", {})["content"][0]["text"])
januaport.call("iso_barriere", {"marke": eingabe["marke"]})

n = eingabe["bytes"]
art = eingabe["art"]
if art == "text":
    sys.stdout.write("a" * n)
elif art == "escape":
    # JSON-Objekt: steht im Ergebnis zweimal, und "<" wird beim Kodieren sechs Byte lang.
    sys.stdout.write('{"n": ' + str(gelesen) + ', "x": "' + "<" * (n - 64) + '"}')
else:
    # Viele kleine Werte: als geparstes Objekt ein Vielfaches ihrer Textlänge.
    sys.stdout.write('{"x": [' + "0," * ((n - 64) // 2) + "0]}")

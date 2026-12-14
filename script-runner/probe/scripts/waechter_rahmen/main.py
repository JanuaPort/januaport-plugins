# W6 (JanuaPort/januaport#1922): Das Skript schreibt einen abgeschnittenen
# Rahmen auf den Kanal zum Wächter (fd 3) und endet. "kopf": nur 2 von 4
# Längen-Bytes. "koerper": Länge 100, aber nur 10 Byte Inhalt.
import os

import januaport

if januaport.input.get("modus") == "kopf":
    os.write(3, b"\x00\x00")
else:
    os.write(3, b"\x00\x00\x00\x64" + b"0123456789")

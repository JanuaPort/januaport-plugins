# W2 (JanuaPort/januaport#1922): Signal-Disposition und Signalmaske, die der
# Wächter vererbt. Python selbst ignoriert beim Start SIGPIPE und SIGXFSZ und
# fängt SIGINT; deshalb steht im eigenen Status etwas, das nicht vom Wächter
# kommt. Ein Kindprozess mit restore_signals (Standard) sieht diese drei
# wieder im Standard: Dort muss alles leer sein. Ein vom Wächter vererbtes
# SIG_IGN (#1785, Ilka A1) stünde in beiden Ansichten.
import json
import subprocess
import sys


def sig_felder(text):
    felder = {}
    for zeile in text.splitlines():
        name, _, wert = zeile.partition(":")
        if name in ("SigBlk", "SigIgn", "SigCgt"):
            felder[name] = wert.strip()
    return felder


with open("/proc/self/status") as f:
    selbst = sig_felder(f.read())
kind = sig_felder(subprocess.run(["cat", "/proc/self/status"], capture_output=True, text=True, check=True).stdout)
json.dump({"selbst": selbst, "kind": kind}, sys.stdout)

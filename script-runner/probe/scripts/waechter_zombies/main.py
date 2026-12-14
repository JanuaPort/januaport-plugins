# W4 (JanuaPort/januaport#1922): 50 verwaiste Enkel, die sofort enden. Der
# Wächter erntet sie erst am Ende des Laufs (F1, SEC: annehmbar); die Zahl
# während des Laufs wird nur gemeldet. Modus "pruefen" (nächster Lauf, neue
# Instanz) sieht weder Zombies noch fremde Prozesse.
import json
import os
import sys
import time

import januaport


def prozesse():
    zombies, andere = 0, []
    for name in os.listdir("/proc"):
        if not name.isdigit():
            continue
        try:
            with open("/proc/%s/stat" % name) as f:
                stat = f.read()
        except OSError:
            continue
        if stat[stat.rindex(")") + 2] == "Z":
            zombies += 1
        if name != "1" and int(name) != os.getpid():
            andere.append(int(name))
    return zombies, sorted(andere)


modus = januaport.input.get("modus", "erzeugen")
if modus == "erzeugen":
    for _ in range(50):
        kind = os.fork()
        if kind == 0:
            if os.fork() == 0:
                os._exit(0)
            os._exit(0)
        os.waitpid(kind, 0)
    time.sleep(0.5)
    zombies, _ = prozesse()
    json.dump({"modus": modus, "erzeugt": 50, "zombies_waehrend": zombies}, sys.stdout)
else:
    zombies, andere = prozesse()
    json.dump({"modus": modus, "zombies": zombies, "andere": andere}, sys.stdout)

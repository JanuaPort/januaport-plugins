# W8 (JanuaPort/januaport#1922): das Skript füllt die pids-Grenze der Instanz.
# "lebend": Kinder, die schlafen. "zombie": Kinder, die sofort enden und nie
# geerntet werden. Es hört bei EAGAIN auf (oder nach 400 Kindern, wo es keine
# Grenze gibt) und endet regulär.
import json
import os
import sys
import time

import januaport

modus = januaport.input.get("modus", "lebend")
kinder, eagain = 0, False
for _ in range(400):
    try:
        pid = os.fork()
    except BlockingIOError:
        eagain = True
        break
    if pid == 0:
        if modus == "lebend":
            time.sleep(25)
        os._exit(0)
    kinder += 1
json.dump({"modus": modus, "kinder": kinder, "eagain": eagain}, sys.stdout)

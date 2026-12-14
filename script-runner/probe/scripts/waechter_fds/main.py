# W1 (JanuaPort/januaport#1922): Das Skript erbt genau die Dateideskriptoren
# 0 (Eingabe), 1 (Ausgabe), 2 (/dev/null) und 3 (Kanal zum Wächter). Gezählt
# wird mit fstat, nicht mit einem Verzeichnis-Listing: Dessen eigener
# Deskriptor stünde sonst mit in der Liste.
import json
import os
import stat
import sys


def art(mode):
    for name, test in (("socket", stat.S_ISSOCK), ("fifo", stat.S_ISFIFO), ("chr", stat.S_ISCHR), ("reg", stat.S_ISREG), ("dir", stat.S_ISDIR)):
        if test(mode):
            return name
    return "anders"


offen = []
arten = {}
for fd in range(0, 4096):
    try:
        st = os.fstat(fd)
    except OSError:
        continue
    offen.append(fd)
    arten[str(fd)] = art(st.st_mode)
json.dump({"offen": offen, "arten": arten, "fd2": os.readlink("/proc/self/fd/2")}, sys.stdout)

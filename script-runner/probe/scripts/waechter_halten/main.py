# W7 (JanuaPort/januaport#1922): ein langer Lauf. Der innere Aufruf zeigt dem
# Test, dass das Skript läuft; dann schläft es, bis docker stop den Container
# beendet.
import time

import januaport

januaport.call("kartei_find", {"q": "halten"})
time.sleep(50)
print("ok")

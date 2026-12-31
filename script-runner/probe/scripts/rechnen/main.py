"""Ein rechnendes Skript: meldet sich an der Barriere und lastet dann einen Kern aus."""

import time

import januaport

januaport.call("iso_barriere", {"marke": januaport.input["marke"]})
ende = time.monotonic() + januaport.input["sekunden"]
while time.monotonic() < ende:
    pass
print("fertig")

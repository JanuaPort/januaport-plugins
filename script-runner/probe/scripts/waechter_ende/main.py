# W5 (JanuaPort/januaport#1922): Das Skript beendet sich selbst auf fünf
# Arten. Der Wächter meldet je ein festes exited (Exit-Code oder Signal).
import os
import signal
import sys

import januaport

modus = januaport.input.get("modus")
if modus == "exit0":
    print("ok")
    sys.exit(0)
if modus == "exit1":
    sys.exit(1)
if modus == "exit3":
    sys.exit(3)
if modus == "sigkill":
    os.kill(os.getpid(), signal.SIGKILL)
if modus == "sigsegv":
    os.kill(os.getpid(), signal.SIGSEGV)
sys.exit(99)

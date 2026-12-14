# W3 (JanuaPort/januaport#1922): Die Umgebung des Skripts ist genau die feste
# Tabelle des Wächters, nichts vom Container, nichts vom Wächter.
import json
import os
import sys

json.dump(dict(os.environ), sys.stdout, sort_keys=True)

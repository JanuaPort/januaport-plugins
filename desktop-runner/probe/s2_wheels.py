"""S2-Zusatz vor s2.py im selben Job."""
import errno
import importlib.util
import os
from pathlib import Path
import re
import shutil
import sys

import januaport

root, = [Path(p) for p in sys.path if p.startswith("/libs/")]
assert re.fullmatch(r"/libs/[0-9a-f]{64}", str(root))
row, = [line for line in Path("/proc/mounts").read_text().splitlines()
        if line.split()[1] == str(root)]
flags = set(row.split()[3].split(","))
assert {"ro", "nosuid", "nodev"} <= flags and "noexec" not in flags
try:
    (root / "schreibprobe").write_bytes(b"x")
except OSError as exc:
    assert exc.errno == errno.EROFS, exc
else:
    raise AssertionError("Cache beschreibbar")
assert (root / "kanarie.pth").is_file() and "JNPT_PTH" not in os.environ
for module in ("pip", "ensurepip"):
    assert importlib.util.find_spec(module) is None
for name in ("pip", "pip3", "pip3.12"):
    assert shutil.which(name) is None

os.environ["OPENBLAS_NUM_THREADS"] = "1"
os.environ["POLARS_MAX_THREADS"] = "1"
import numpy
import polars

for package in (numpy, polars):
    assert Path(package.__file__).is_relative_to(root)
assert numpy.arange(4).sum() == polars.Series([0, 1, 2, 3]).sum() == 6
januaport.log("S2 LIBS OK", numpy.__version__, polars.__version__, "EROFS", row)

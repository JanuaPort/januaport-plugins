"""Gegenstück in Python: Zeit und Bedarf des UIA-Wegs über comtypes/pywinauto."""
import sys
import time
t = time.perf_counter()
from pywinauto import Application
t1 = time.perf_counter()
d = Application(backend="uia").connect(title=sys.argv[1], timeout=10).window(title=sys.argv[1]).wrapper_object()
n = d.descendants()
t2 = time.perf_counter()
print(f"python uia: Import {1000*(t1-t):.0f} ms, Lesen {1000*(t2-t1):.0f} ms, {len(n)} Knoten")
for e in n[:12]:
    i = e.element_info
    print("  py", i.control_type, repr(i.automation_id), i.class_name, repr(i.name))

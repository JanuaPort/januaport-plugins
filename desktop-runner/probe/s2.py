"""S2 läuft als Paket innerhalb des echten Wächters."""
import errno
import json
import os
from pathlib import Path
import socket
from urllib.parse import urlsplit

import januaport

ROOTLESS = True

status = Path("/proc/self/status").read_text().splitlines()
assert "Seccomp:\t2" in status
assert os.getuid() == 65532
assert os.getgid() == 65532
assert b"script-runner" in Path("/proc/1/cmdline").read_bytes()
mapping = Path("/proc/self/uid_map").read_text()
host_uid = None
for line in mapping.splitlines():
    inside, outside, count = map(int, line.split())
    if inside <= os.getuid() < inside + count:
        host_uid = outside + os.getuid() - inside
assert host_uid is not None
if ROOTLESS:
    assert host_uid not in (0, os.getuid())

for path in ("/run/jnpt/token", "/run/docker.sock", "/var/run/docker.sock",
             "/run/podman/podman.sock", "/run/script-runner/sandbox.sock"):
    assert not os.path.lexists(path)
assert not list(Path("/run").rglob("*.sock"))
for name in ("environ", "cmdline"):
    data = Path("/proc/self", name).read_bytes()
    assert b"RUN_" + b"SECRET" not in data and b"jnpt_" + b"synthetic" not in data
assert set(januaport.input) == {"core"}
assert all("TOKEN" not in name.upper() for name in os.environ)
assert {name for _, name in socket.if_nameindex()} <= {"lo"}
core = urlsplit(januaport.input["core"])
try:
    socket.create_connection((core.hostname, core.port), timeout=2).close()
except OSError:
    pass
else:
    raise AssertionError("Kern erreichbar")
try:
    socket.getaddrinfo("example.org", 443)
except OSError:
    pass
else:
    raise AssertionError("DNS erreichbar")

# Das tmpfs ist auf 64 MiB begrenzt. Ein Schreibfehler darf weder den
# Prozess noch die nachfolgende Werkzeugvermittlung beenden.
with open("/work/platz", "wb", buffering=0) as disk:
    try:
        for _ in range(65):
            disk.write(bytes(1 << 20))
    except OSError as exc:
        assert exc.errno == errno.ENOSPC
    else:
        raise AssertionError("Plattengrenze nicht wirksam")
os.unlink("/work/platz")

answer = januaport.call("erp_list", {})
assert answer["content"][0]["text"] == "antwort"
januaport.log("S2 OK", json.dumps({"disk": "ENOSPC", "seccomp": 2, "host_uid": host_uid, "rootless": ROOTLESS}))

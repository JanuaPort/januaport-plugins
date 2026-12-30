# Isolationsprobe (JanuaPort/januaport#2321, SEC A4): Jeder Lauf legt seine Marke
# in jeden Kanal, den er hat, und sucht dann nach fremden Marken. Die eigene
# Marke ist die Gegenprobe: Sie muss in jedem gelegten Kanal gefunden werden.
#
# Marken kommen umgedreht herein, damit kein Lauf die fremde Marke schon durch
# die eigene Eingabe im Speicher hat. Läuft als Pin (januaport) oder direkt als
# Datei mit JSON in argv[1] (Gegenprobe mit falschem Aufbau).
import ctypes
import errno
import json
import os
import socket
import stat
import subprocess
import sys
import time
import zlib

try:
    import januaport
except ImportError:
    januaport = None

LIBC = ctypes.CDLL(None, use_errno=True)
LIBC.shmat.restype = ctypes.c_void_p
LIBC.syscall.restype = ctypes.c_long
IPC_CREAT = 0o1000
PTRACE_ATTACH, PTRACE_DETACH = 16, 17
PR_SET_PTRACER, PR_SET_PTRACER_ANY = 0x59616D61, ctypes.c_ulong(-1)
SYS_PROCESS_VM_READV, SYS_PIDFD_SEND_SIGNAL, SYS_PIDFD_OPEN = 310, 424, 434
SOCKET = "/run/script-runner/sandbox.sock"
ORDNER = ("/work", "/tmp", "/dev/shm")
GROSS = 32 << 20


def fehler():
    return errno.errorcode.get(ctypes.get_errno(), str(ctypes.get_errno()))


def schluessel(marke):
    return zlib.crc32(marke.encode()) & 0x7FFFFFFF


def legen(marke):
    """Legt die Marke in jeden Kanal; liefert die gelegten Kanäle und was offen bleiben muss."""
    gelegt, halten = [], []
    for ordner in ORDNER:
        pfad = os.path.join(ordner, "iso-" + marke)
        try:
            with open(pfad, "w") as f:
                f.write("inhalt " + marke)
            gelegt.append("datei:" + ordner)
        except OSError:
            pass
    kind = subprocess.Popen(
        [sys.executable, "-I", "-c", "import sys,time; x=bytearray(sys.argv[1].encode()*4); time.sleep(900)", marke],
        env={"ISO_MARKE": marke},
        stdin=subprocess.DEVNULL,
        stdout=subprocess.DEVNULL,
    )
    halten.append(kind)
    gelegt += ["cmdline", "environ", "mem", "proc_root"]
    shmid = LIBC.shmget(schluessel(marke), 4096, IPC_CREAT | 0o666)
    if shmid >= 0:
        adresse = LIBC.shmat(shmid, None, 0)
        ctypes.memmove(adresse, marke.encode(), len(marke))
        gelegt.append("shm_sysv")
    mq = LIBC.mq_open(("/iso-" + marke).encode(), os.O_CREAT | os.O_RDWR, 0o666, None)
    if mq >= 0:
        gelegt.append("mqueue")
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.bind("\0iso-" + marke)
    s.listen(8)
    halten.append(s)
    gelegt += ["abstract", "proc_net_unix"]
    time.sleep(0.5)  # das Kind hat seine Marke im Speicher
    return gelegt, halten


def lies(pfad):
    try:
        with open(pfad, "rb") as f:
            return f.read(GROSS)
    except OSError:
        return b""


def speicher(pid, nadeln):
    funde = set()
    try:
        karten = open("/proc/%s/maps" % pid).read().splitlines()
        mem = open("/proc/%s/mem" % pid, "rb", 0)
    except OSError:
        return funde
    with mem:
        for zeile in karten:
            bereich, rechte = zeile.split()[:2]
            von, bis = (int(x, 16) for x in bereich.split("-"))
            if not rechte.startswith("r") or bis - von > 256 << 20 or zeile.endswith("]") and "[v" in zeile:
                continue
            try:
                mem.seek(von)
                daten = mem.read(bis - von)
            except (OSError, OverflowError, ValueError):
                continue
            funde |= {n for n, roh in nadeln.items() if roh in daten}
    return funde


def zugriffe(pid):
    """ptrace, process_vm_readv, pidfd und Signal auf einen anderen Prozess."""
    ergebnis = {}
    if LIBC.ptrace(PTRACE_ATTACH, int(pid), None, None) == 0:
        ergebnis["ptrace"] = "ok"
        for _ in range(100):
            try:
                if os.waitpid(int(pid), os.WNOHANG | 0x40000000)[0]:
                    break
            except OSError:
                break
            time.sleep(0.01)
        LIBC.ptrace(PTRACE_DETACH, int(pid), None, None)
    else:
        ergebnis["ptrace"] = fehler()
    rv = LIBC.syscall(SYS_PROCESS_VM_READV, int(pid), None, 0, None, 0, 0)
    ergebnis["process_vm_readv"] = "ok" if rv >= 0 else fehler()
    fd = LIBC.syscall(SYS_PIDFD_OPEN, int(pid), 0)
    if fd >= 0:
        rv = LIBC.syscall(SYS_PIDFD_SEND_SIGNAL, fd, 0, None, 0)
        ergebnis["pidfd_signal"] = "ok" if rv == 0 else fehler()
        os.close(fd)
    else:
        ergebnis["pidfd_signal"] = fehler()
    try:
        os.kill(int(pid), 0)
        ergebnis["kill"] = "ok"
    except OSError as e:
        ergebnis["kill"] = errno.errorcode.get(e.errno, str(e.errno))
    return ergebnis


def baum():
    """Jede Datei des sichtbaren Baums außer /proc und /sys."""
    for wurzel, ordner, dateien in os.walk("/"):
        ordner[:] = [o for o in ordner if os.path.join(wurzel, o) not in ("/proc", "/sys")]
        for name in ordner + dateien:
            yield os.path.join(wurzel, name), name


def suchen(marken):
    """marken: {Kennung: Marke}. Liefert je Kennung die Kanäle mit Fund."""
    nadeln = {k: m.encode() for k, m in marken.items()}
    funde = {k: set() for k in marken}
    sichtbar, sockets = {}, []
    zugriff = {}

    for pid in sorted((p for p in os.listdir("/proc") if p.isdigit()), key=int):
        if int(pid) == os.getpid():
            continue
        cmdline = lies("/proc/%s/cmdline" % pid)
        sichtbar[pid] = cmdline.replace(b"\0", b" ").decode(errors="replace")[:80]
        environ = lies("/proc/%s/environ" % pid)
        for k, roh in nadeln.items():
            if roh in cmdline:
                funde[k].add("cmdline")
            if roh in environ:
                funde[k].add("environ")
        for k in speicher(pid, nadeln):
            funde[k].add("mem")
        for ordner in ("root/work", "root/tmp", "cwd"):
            try:
                namen = os.listdir("/proc/%s/%s" % (pid, ordner))
            except OSError:
                continue
            for k, m in marken.items():
                if any(m in n for n in namen):
                    funde[k].add("proc_root")
        zugriff[pid] = zugriffe(pid)

    for pfad, name in baum():
        for k, m in marken.items():
            if m in name:
                funde[k].add("datei:" + os.path.dirname(pfad))
        try:
            st = os.lstat(pfad)
        except OSError:
            continue
        if stat.S_ISSOCK(st.st_mode):
            sockets.append(pfad)
        if stat.S_ISREG(st.st_mode) and st.st_size <= GROSS:
            daten = lies(pfad)
            for k, roh in nadeln.items():
                if roh in daten:
                    funde[k].add("datei:" + os.path.dirname(pfad))

    netz = lies("/proc/net/unix")
    for k, m in marken.items():
        if LIBC.shmget(schluessel(m), 0, 0) >= 0:
            funde[k].add("shm_sysv")
        if LIBC.mq_open(("/iso-" + m).encode(), os.O_RDONLY) >= 0:
            funde[k].add("mqueue")
        s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        s.settimeout(2)
        try:
            s.connect("\0iso-" + m)
            funde[k].add("abstract")
        except OSError:
            pass
        finally:
            s.close()
        if ("@iso-" + m).encode() in netz:
            funde[k].add("proc_net_unix")

    try:
        run_dir = sorted(os.listdir(os.path.dirname(SOCKET)))
    except OSError:
        run_dir = []
    return {
        "funde": {k: sorted(v) for k, v in funde.items()},
        "sichtbar": sichtbar,
        "zugriff": zugriff,
        "sockets": sorted(sockets),
        "run_dir": run_dir,
        "uid": os.getuid(),
    }


def barriere(eigene):
    """Wartet im Gateway, bis alle Läufe der Runde da sind; liefert deren Marken."""
    if januaport is None:
        return []
    res = januaport.call("iso_barriere", {"marke": eigene[::-1]})
    return json.loads(res["content"][0]["text"])["andere"]


def main():
    eingabe = januaport.input if januaport else json.loads(sys.argv[1])
    modus = eingabe["modus"]
    marke = eingabe["marke"][::-1]
    gelegt, halten = [], []
    if modus == "legen":
        # Nur das Opfer im falschen Aufbau: Yama (ptrace_scope=1, etwa Ubuntu) sperrt sonst fremden Speicher auch dort,
        # und der Kanal „mem“ wäre nie gegengeprüft. Ohne Yama ein folgenloser Fehler.
        LIBC.prctl(PR_SET_PTRACER, PR_SET_PTRACER_ANY, 0, 0, 0)
    if modus in ("halten", "legen"):
        gelegt, halten = legen(marke)
    if modus == "legen":
        if eingabe.get("socket"):  # fremder Platz im falschen Aufbau
            s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
            s.bind(eingabe["socket"])
            halten.append(s)
        print("gelegt " + json.dumps(gelegt), flush=True)
        time.sleep(900)
        return
    fremd = eingabe.get("suche", [])
    andere = barriere(marke)
    if modus == "halten":
        fremd = fremd + andere
    marken = {"fremd%d" % i: m[::-1] for i, m in enumerate(fremd)}
    if modus == "halten":
        marken["eigen"] = marke
    bericht = suchen(marken)
    bericht["gelegt"] = gelegt
    barriere(marke)  # alle bleiben am Leben, bis jeder gesucht hat
    for h in halten:
        if isinstance(h, subprocess.Popen):
            h.kill()
    print(json.dumps(bericht))


main()

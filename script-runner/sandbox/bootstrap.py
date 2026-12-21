# Bootstrap des Skript-Läufers (JanuaPort/januaport#928). Der Wächter startet
#   python -I bootstrap.py <pin-ordner> <einstieg> [<lock-hash>]
# Das Skript liest seine Eingabe als JSON von stdin (auch als
# januaport.input), schreibt seine Ausgabe nach stdout und ruft Werkzeuge mit
# januaport.call(name, arguments). Mit `etl_stream` im Manifest liest es einen
# Rohstrom mit januaport.etl_stream(...) (Vertragsfassung 3, #1215), siehe dort.
# januaport.log goes only to run _meta (M6).
# Der Wächter leitet stderr immer nach /dev/null (M6). Nur im Kanal
# stdio teilt stdout das begrenzte Laufprotokoll mit januaport.log (#2065).
# Ausnahmen melden ausschließlich error_type und gegebenenfalls error_at.
# Bei einer Ausnahme meldet der Bootstrap nur
# den Klassennamen und die Stelle im gepinnten Baum.
import base64
import hashlib
import io
import json
import os
import re
import runpy
import socket
import stat
import struct
import sys
import threading
import types

PIN = os.path.realpath(sys.argv[1])
ENTRY = sys.argv[2]
# Bibliotheken (#1041): Lock-Hash aus dem job, vom Wächter als 64 Hex geprüft.
# Das Nur-Lese-Volume liegt unter /libs/<hash>. Es kommt per sys.path.append
# in den Suchpfad, nie über site: keine .pth-Dateien, keine Entry-Points.
LIBS_ROOT = "/libs"
LIBS = sys.argv[3] if len(sys.argv) > 3 else None

_chan = None  # der Kanal zum Wächter (fd 3); _main öffnet ihn
_gesperrt = None
_objekt_leser = None
_next_id = 0
_next_etl_id = 0
_send_lock = threading.Lock()


def _send(obj):
    body = json.dumps(obj).encode("utf-8")
    with _send_lock:
        if _chan is _gesperrt:
            raise ConnectionError("Rahmenkanal nicht synchron")
        _chan.sendall(struct.pack(">I", len(body)) + body)


def log(*parts):
    """Append a line to the run log in _meta; never to daemon logs.

    Like print, parts are separated by a space; a final newline is always added.
    The guard caps the run log at 64 KiB, including its truncation marker.
    """
    text = " ".join(part if isinstance(part, str) else str(part) for part in parts) + "\n"
    # Even escaped Unicode stays well below the frame reader's byte limit.
    for start in range(0, len(text), 8192):
        _send({"type": "log", "data": text[start:start + 8192]})


def _recv_exact(n):
    buf = b""
    while len(buf) < n:
        chunk = _chan.recv(n - len(buf))
        if not chunk:
            raise ConnectionError("Verbindung zum Wächter beendet")
        if _objekt_leser is not None:
            _objekt_leser.im_rahmen = True
        buf += chunk
    return buf


def _recv():
    (n,) = struct.unpack(">I", _recv_exact(4))
    msg = json.loads(_recv_exact(n))
    if _objekt_leser is not None:
        _objekt_leser.empfangen(msg)
    return msg


class ToolError(Exception):
    """Ein Werkzeug hat mit isError geantwortet."""


def call(name, arguments=None):
    """Ruft ein im Manifest deklariertes JanuaPort-Werkzeug auf und gibt das
    CallToolResult als dict zurück. Wirft ToolError bei isError."""
    global _next_id
    _next_id += 1
    _send({"type": "tool_call", "id": _next_id, "name": name, "arguments": arguments or {}})
    msg = _recv()
    result = msg.get("result") or {}
    if result.get("isError"):
        texts = [c.get("text", "") for c in result.get("content") or [] if isinstance(c, dict)]
        raise ToolError(" ".join(texts) or name)
    return result


# --- ETL-Rohstrom (Vertragsfassung 3, JanuaPort/januaport#1215) -----------------
#
# Das Skript hat kein Netz. Der vermittler ruft den Kern und reicht den Strom
# stückweise durch (Pull): auf jedes etl_next folgt genau ein etl_chunk oder
# etl_end. Ein Stück ist an beliebiger Bytegrenze geschnitten; die Zeilen
# (NDJSON) setzt dieses SDK über Stückgrenzen hinweg zusammen.

# Das Gateway schreibt Zeilen bis 1 MiB; ein längerer Rest ohne Zeilenumbruch
# ist kein Strom mehr, den das SDK weiter puffert.
_MAX_LINE = 2 << 20
# Gründe des Endsatzes (geschlossene Menge des Gateways) und des vermittlers;
# alles andere wird nie als Text weitergegeben.
_END_GRUENDE = frozenset([
    "deckel", "wandzeit", "widerruf", "laufende", "freigabe", "integration", "shutdown", "fehler",
    "abgebrochen", "grenze", "vertrag", "geschlossen",
])


class StreamEnded(Exception):
    """Der Strom ist nicht mit dem Endsatz `fertig` zu Ende gegangen. Ein
    unvollständiger Datenstand ist KEIN Erfolg: Den Fehler nicht schlucken und
    nicht übernehmen, was bis hierher gelesen wurde.

    Attribute: grund (deckel, wandzeit, widerruf, laufende, freigabe,
    integration, shutdown, fehler vom Gateway; abgebrochen, grenze, vertrag,
    geschlossen vom vermittler), zeilen (gelesene Zeilen), bytes (gelesene Bytes).
    Der Text ist fest und enthält nie Zeileninhalt."""

    def __init__(self, grund, zeilen=0, bytes=0):
        super().__init__("Der ETL-Strom endete vor dem Endsatz fertig: " + grund)
        self.grund = grund
        self.zeilen = zeilen
        self.bytes = bytes


class StreamRefused(Exception):
    """Das Gateway hat den Strom nicht gestartet (zum Beispiel belegt, Deckel
    erreicht, nicht freigegeben). code ist der HTTP-Status (409, 429, 503, ...),
    retry_after die Wartezeit in Sekunden oder None. Das SDK wiederholt nie
    selbst, und das Skript soll es auch nicht in einer Schleife tun: Die
    Wandzeit des Laufs begrenzt jede Wiederholung."""

    def __init__(self, code=None, retry_after=None):
        super().__init__("Der ETL-Strom wurde abgewiesen.")
        self.code = code
        self.retry_after = retry_after


def _end_grund(value):
    return value if isinstance(value, str) and value in _END_GRUENDE else "vertrag"


def etl_stream(integration, query_id, params=None):
    """Liest den Rohstrom einer deklarierten Abfrage und liefert die Zeilen als
    dicts, eine nach der anderen. Es ist ein Iterator: Nie wird der Strom
    gesammelt, gehalten wird höchstens ein Stück (256 KiB) und eine Teilzeile.

        for row in januaport.etl_stream("erp_db", "offene_posten", {"stichtag": "2026-11-18"}):
            ...

    Der Strom endet normal nur beim Endsatz `fertig`; der Endsatz selbst wird
    nicht geliefert. Jedes andere Ende wirft StreamEnded (auch ein fehlender
    Endsatz: StreamEnded("abgebrochen")), eine Abweisung wirft StreamRefused.
    Pro Lauf gibt es genau einen Strom. Vorzeitiges Verlassen (break, close())
    schließt ihn; der Lauf endet dann als error/stream.

    Regeln (E6): Stromzeilen NIE drucken oder loggen, höchstens Zähler: alles,
    was ein Skript ausgibt, steht im Lauf-Ergebnis. Zuerst in ein Zwischenziel
    schreiben und erst NACH `fertig` übernehmen. Nicht in einer Schleife
    wiederholen. Rohdaten haben die Pseudonymisierung des Gateways nicht
    durchlaufen."""
    global _next_etl_id
    _next_etl_id += 1
    sid = _next_etl_id
    msg = {"type": "etl_open", "id": sid, "integration": integration, "query_id": query_id}
    if params is not None:
        msg["params"] = params
    _send(msg)
    buf = b""
    total = 0
    rows = 0
    finished = False  # der Strom ist beim vermittler zu Ende, ein close ist nicht mehr nötig
    try:
        while True:
            _send({"type": "etl_next", "id": sid})
            reply = _recv()
            kind = reply.get("type")
            if reply.get("id") != sid or kind not in ("etl_chunk", "etl_end"):
                raise StreamEnded("vertrag", rows, total)
            if kind == "etl_end":
                finished = True
                status = reply.get("status")
                if status == "abgewiesen":
                    raise StreamRefused(reply.get("code"), reply.get("retry_after_s"))
                if status == "eof":
                    raise StreamEnded("abgebrochen", rows, total)
                raise StreamEnded(_end_grund(status), rows, total)
            data = base64.b64decode(reply.get("data_b64", ""))
            total += len(data)
            buf += data
            pos = 0
            while True:
                nl = buf.find(b"\n", pos)
                if nl < 0:
                    break
                line = buf[pos:nl]
                pos = nl + 1
                if not line.strip():
                    continue
                try:
                    rec = json.loads(line)
                except ValueError:
                    raise StreamEnded("vertrag", rows, total) from None
                kind = rec.get("t") if isinstance(rec, dict) else None
                if kind == "row" and isinstance(rec.get("d"), dict):
                    rows += 1
                    yield rec["d"]
                elif kind == "end" and isinstance(rec.get("grund"), str):
                    finished = True  # das Gateway beendet den Strom von selbst
                    if rec["grund"] == "fertig":
                        return
                    raise StreamEnded(_end_grund(rec["grund"]), rows, total)
                else:
                    raise StreamEnded("vertrag", rows, total)
            buf = buf[pos:]
            if len(buf) > _MAX_LINE:
                raise StreamEnded("grenze", rows, total)
    finally:
        if not finished:
            try:
                _send({"type": "etl_next", "id": sid, "close": True})
                _recv()  # die Antwort gehört zu diesem close, nie zum nächsten call()
            except Exception:
                pass


def _error_at(exc):
    where = None
    tb = exc.__traceback__
    while tb is not None:
        path = os.path.realpath(tb.tb_frame.f_code.co_filename)
        if path.startswith(PIN + os.sep):
            where = "%s:%d" % (os.path.relpath(path, PIN), tb.tb_lineno)
        tb = tb.tb_next
    return where


# Objekt-Pull (#2067). Nur die Linux-Sandbox stellt /work bereit.
_WORK = "/work"
_objekt_lock = threading.Lock()
_objekt_id = 0


class ObjektFehler(Exception):
    def __init__(self, status):
        self.status = status
        super().__init__(status)


def _pruefe(ok):
    if not ok:
        raise ObjektFehler("vertrag")


class _ObjektLeser:
    def __init__(self, oid):
        self.oid = oid
        self.beendet = False
        self.im_rahmen = False
        self.gesendet = False

    def empfangen(self, msg):
        # Den Endzustand schon an der Rahmengrenze festhalten. Selbst eine
        # Ausnahme vor der fachlichen Prüfung darf kein zweites Ende erwarten.
        if (isinstance(msg, dict) and type(msg.get("id")) is int
                and msg["id"] == self.oid and msg.get("type") == "objekt_end"):
            self.beendet = True
        self.im_rahmen = False

    def antwort(self):
        msg = _recv()
        _pruefe(isinstance(msg, dict) and type(msg.get("id")) is int and msg["id"] == self.oid)
        typ = msg.get("type")
        if typ == "objekt_end":
            _pruefe(msg.keys() == {"type", "id", "status", "bytes", "sha256"})
            status = msg["status"]
            if status in ("abgewiesen", "zu_gross", "abgebrochen", "fehler", "vertrag", "nicht_verfuegbar"):
                raise ObjektFehler(status)
            _pruefe(status == "ok" and type(msg["bytes"]) is int)
        elif typ == "objekt_bereit":
            _pruefe(msg.keys() == {"type", "id", "laenge"})
            _pruefe(type(msg["laenge"]) is int and 0 <= msg["laenge"] <= 5 << 30)
        else:
            _pruefe(typ == "objekt_chunk" and msg.keys() == {"type", "id", "data_b64"})
        return msg

    def abbrechen(self):
        global _gesperrt
        try:
            _send(dict(type="objekt_close", id=self.oid))
            if self.im_rahmen or not self.gesendet:
                # Nach Teil-Empfang oder unbestätigtem Senden ist die
                # nächste Rahmengrenze unbekannt.
                _gesperrt = _chan
                return
            # Höchstens eine Antwort auf open/next kann dem Ende vorausgehen.
            # Bei einem bereits unterwegs befindlichen Ende bleibt close stumm.
            for _ in range(2):
                msg = _recv()
                _pruefe(type(msg.get("id")) is int and msg["id"] == self.oid)
                if msg.get("type") == "objekt_end":
                    return
                _pruefe(msg.get("type") in ("objekt_bereit", "objekt_chunk"))
            _gesperrt = _chan
        except BaseException:
            # Auch ein Fehler beim Aufräumen darf den Auslöser nicht verdecken.
            _gesperrt = _chan


def _objekt_kopieren(ablage, schluessel, datei):
    global _objekt_id, _objekt_leser
    _objekt_id += 1
    leser = _ObjektLeser(_objekt_id)
    try:
        _objekt_leser = leser
        _send(dict(type="objekt_open", id=leser.oid, ablage=ablage, schluessel=schluessel, richtung="lesen"))
        leser.gesendet = True
        start = leser.antwort()
        _pruefe(start["type"] == "objekt_bereit")
        laenge = start["laenge"]
        sha = hashlib.sha256()
        anzahl = 0
        while True:
            _send(dict(type="objekt_next", id=leser.oid))
            msg = leser.antwort()
            if msg["type"] == "objekt_end":
                _pruefe(anzahl == laenge and msg["bytes"] == anzahl)
                _pruefe(sha.hexdigest() == msg["sha256"])
                return
            _pruefe(msg["type"] == "objekt_chunk" and isinstance(msg["data_b64"], str))
            block = base64.b64decode(msg["data_b64"], validate=True)
            _pruefe(0 < len(block) <= 256 << 10)
            anzahl += len(block)
            _pruefe(anzahl <= laenge)
            datei.write(block)
            sha.update(block)
    finally:
        _objekt_leser = None
        if not leser.beendet:
            leser.abbrechen()


def _objekt_ziel(ablage, schluessel, ziel):
    teile = ziel.split("/")
    _pruefe(all(t not in ("", ".", "..") and "\\" not in t for t in teile))
    # Jeder Schritt bleibt am geöffneten Verzeichnis verankert. Ein Tausch
    # gegen einen Symlink lenkt weder Schreiben noch Umbenennen um.
    flags = os.O_DIRECTORY | os.O_NOFOLLOW | os.O_RDONLY
    ordner = os.open(_WORK, flags)
    try:
        for teil in teile[:-1]:
            neu = os.open(teil, flags, dir_fd=ordner)
            os.close(ordner)
            ordner = neu
        name = teile[-1]
        try:
            info = os.stat(name, dir_fd=ordner, follow_symlinks=False)
        except FileNotFoundError:
            pass
        else:
            _pruefe(stat.S_ISREG(info.st_mode))
        tmp = ".objekt-" + os.urandom(16).hex()
        fd = os.open(tmp, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600, dir_fd=ordner)
        try:
            with os.fdopen(fd, "wb") as datei:
                _objekt_kopieren(ablage, schluessel, datei)
            os.replace(tmp, name, src_dir_fd=ordner, dst_dir_fd=ordner)
        except BaseException:
            os.unlink(tmp, dir_fd=ordner)
            raise
    finally:
        os.close(ordner)


def objekt_lesen(ablage, schluessel, ziel):
    """Liest nach /work/<ziel>. Bei Fehler bleibt das bisherige Ziel erhalten."""
    _pruefe(isinstance(ablage, str) and re.fullmatch("[a-z][a-z0-9_-]{0,127}", ablage))
    _pruefe(isinstance(schluessel, str) and isinstance(ziel, str))
    if not _objekt_lock.acquire(blocking=False):
        raise ObjektFehler("abgewiesen")
    try:
        _pruefe(len(schluessel.encode()) <= 256 and ".." not in schluessel)
        for segment in schluessel.split("/"):
            _pruefe(segment not in ("", ".") and len(segment.encode()) <= 255)
            _pruefe(not re.search(r"[\\\x00-\x1f\x7f-\x9f]", segment))
        _objekt_ziel(ablage, schluessel, ziel)
    except ConnectionError:
        raise ObjektFehler("abgebrochen") from None
    except (ValueError, TypeError):
        raise ObjektFehler("vertrag") from None
    except OSError:
        raise ObjektFehler("fehler") from None
    finally:
        _objekt_lock.release()


def _make_module(raw):
    mod = types.ModuleType("januaport")
    mod.input = json.loads(raw) if raw.strip() else {}
    mod.objekt_lesen = objekt_lesen
    mod.ObjektFehler = ObjektFehler
    mod.call = call
    mod.log = log
    mod.ToolError = ToolError
    mod.etl_stream = etl_stream
    mod.StreamEnded = StreamEnded
    mod.StreamRefused = StreamRefused
    return mod


def _main():
    global _chan
    _chan = socket.socket(fileno=3)
    sys.dont_write_bytecode = True
    raw = sys.stdin.read()
    sys.stdin = io.StringIO("")
    sys.modules["januaport"] = _make_module(raw)
    sys.path[:0] = [PIN, os.path.join(PIN, "vendor")]
    if LIBS is not None:
        if len(LIBS) != 64 or any(c not in "0123456789abcdef" for c in LIBS):
            os._exit(1)
        sys.path.append(os.path.join(LIBS_ROOT, LIBS))
    code = 0
    try:
        runpy.run_path(os.path.join(PIN, ENTRY), run_name="__main__")
    except SystemExit as e:
        if e.code is None:
            code = 0
        elif isinstance(e.code, int):
            code = e.code
        else:
            code = 1
    except BaseException as e:  # noqa: B036 — jede Ausnahme endet hier, ohne Text
        report = {"type": "error", "error_type": type(e).__name__}
        where = _error_at(e)
        if where:
            report["error_at"] = where
        try:
            _send(report)
        except Exception:
            pass
        code = 1
    try:
        sys.stdout.flush()
    except Exception:
        pass
    os._exit(code)


if __name__ == "__main__":
    _main()

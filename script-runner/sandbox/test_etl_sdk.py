"""Tests des ETL- und Objekt-SDK in bootstrap.py (JanuaPort/januaport#1215 P2).

Aufruf: python test_etl_sdk.py  (Standardbibliothek, kein Docker, kein Netz).
bootstrap.py wird als Modul geladen; der Kanal zum Wächter ist ein Fake, der
den vermittler nachstellt (etl_open/etl_next -> etl_chunk/etl_end).
"""
import base64
import gc
import hashlib
import tempfile
from pathlib import Path
import importlib.util
import json
import os
import struct
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))


def load_bootstrap():
    sys.argv = ["bootstrap.py", HERE, "main.py"]
    spec = importlib.util.spec_from_file_location("bootstrap_under_test", os.path.join(HERE, "bootstrap.py"))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def end_line(grund, zeilen=0, nbytes=0):
    return ('{"t":"end","grund":"%s","zeilen":%d,"bytes":%d}\n' % (grund, zeilen, nbytes)).encode()


def row_line(d):
    return (json.dumps({"t": "row", "d": d}, ensure_ascii=False) + "\n").encode("utf-8")


class FakeChan:
    """Stellt Wächter und vermittler nach. chunks: Liste von bytes (so geschnitten
    wie geliefert); final: Antwort, wenn die Stücke aufgebraucht sind; replies:
    fertige Antworten statt Stücke."""

    def __init__(self, chunks=(), final=None, replies=None):
        self.chunks = list(chunks)
        self.final = final if final is not None else {"status": "eof"}
        self.replies = replies
        self.sent = []
        self.inbox = bytearray()

    # --- Bootstrap-Seite
    def sendall(self, data):
        (n,) = struct.unpack(">I", data[:4])
        assert len(data) == 4 + n, "genau ein Rahmen je sendall"
        msg = json.loads(data[4:])
        self.sent.append(msg)
        self.answer(msg)

    def recv(self, n):
        out = bytes(self.inbox[:n])
        del self.inbox[:n]
        return out

    # --- vermittler-Seite
    def push(self, obj):
        body = json.dumps(obj).encode()
        self.inbox += struct.pack(">I", len(body)) + body

    def answer(self, msg):
        t = msg["type"]
        if t == "etl_next":
            if msg.get("close"):
                self.push({"type": "etl_end", "id": msg["id"], "status": "geschlossen"})
            elif self.replies is not None:
                if self.replies:
                    self.push(dict(self.replies.pop(0), id=msg["id"]))
            elif self.chunks:
                self.push({"type": "etl_chunk", "id": msg["id"], "data_b64": base64.b64encode(self.chunks.pop(0)).decode()})
            else:
                self.push(dict(self.final, type="etl_end", id=msg["id"]))
        elif t == "tool_call":
            self.push({"type": "tool_result", "id": msg["id"], "result": {"content": [{"type": "text", "text": "{}"}]}})

    def types(self):
        return [(m["type"], bool(m.get("close"))) for m in self.sent]


def cut(data, sizes):
    out, i = [], 0
    for s in sizes:
        out.append(data[i:i + s])
        i += s
    if i < len(data):
        out.append(data[i:])
    return [c for c in out if c]


class EtlSdkTest(unittest.TestCase):
    def setUp(self):
        self.b = load_bootstrap()

    def use(self, chan):
        self.b._chan = chan
        return chan

    def test_module_exports(self):
        mod = self.b._make_module("{}")
        for name in ("etl_stream", "StreamEnded", "StreamRefused", "call", "log", "ToolError", "input"):
            self.assertTrue(hasattr(mod, name), name)

    def test_lines_assembled_across_chunk_boundaries_and_multibyte(self):
        rows = [{"nr": i, "name": "Müller-Straße ä€ %d" % i} for i in range(40)]
        body = b"".join(row_line(r) for r in rows) + end_line("fertig", 40)
        # absichtlich krumme Schnitte, auch mitten in einem Mehrbyte-Zeichen
        chunks = cut(body, [5, 1, 2, 31, 7, 100, 3, 250, 11])
        chan = self.use(FakeChan(chunks))
        got = list(self.b.etl_stream("erp", "q"))
        self.assertEqual(got, rows)
        # nach dem Endsatz fertig: kein weiteres etl_next, kein close
        types = chan.types()
        self.assertEqual(types[0], ("etl_open", False))
        self.assertNotIn(("etl_next", True), types)
        self.assertEqual(types.count(("etl_next", False)), len(chunks))
        self.assertEqual(chan.chunks, [])

    def test_rows_are_dicts_and_end_line_not_yielded(self):
        body = row_line({"a": 1}) + end_line("fertig", 1)
        self.use(FakeChan([body]))
        self.assertEqual(list(self.b.etl_stream("erp", "q", {"x": 1})), [{"a": 1}])

    def test_open_frame_carries_params(self):
        chan = self.use(FakeChan([end_line("fertig")]))
        list(self.b.etl_stream("erp_db", "offene_posten", {"stichtag": "2026-11-18"}))
        opened = chan.sent[0]
        self.assertEqual((opened["type"], opened["integration"], opened["query_id"], opened["params"]),
                         ("etl_open", "erp_db", "offene_posten", {"stichtag": "2026-11-18"}))
        chan2 = self.use(FakeChan([end_line("fertig")]))
        list(self.b.etl_stream("erp_db", "q"))
        self.assertNotIn("params", chan2.sent[0])

    def test_pull_model_one_next_per_chunk_no_prefetch(self):
        chunks = [row_line({"i": i}) * 3 for i in range(5)] + [end_line("fertig")]
        chan = self.use(FakeChan(chunks))
        it = self.b.etl_stream("erp", "q")
        first = next(it)
        self.assertEqual(first, {"i": 0})
        self.assertEqual(chan.types().count(("etl_next", False)), 1)
        next(it)
        next(it)  # noch dasselbe Stück
        self.assertEqual(chan.types().count(("etl_next", False)), 1)
        next(it)  # erst jetzt das zweite Stück
        self.assertEqual(chan.types().count(("etl_next", False)), 2)
        it.close()

    def test_generator_never_collects(self):
        # Ein langer Strom, in kleinen Stücken: gehalten wird höchstens ein Stück.
        line = row_line({"pad": "x" * 200})
        chan = self.use(FakeChan([line * 50] * 200 + [end_line("fertig", 10000)]))
        count = 0
        for _ in self.b.etl_stream("erp", "q"):
            count += 1
            if count == 120:
                # 120 Zeilen = 3 Stücke gezogen, die übrigen 197 nicht vorgeholt
                self.assertLessEqual(chan.types().count(("etl_next", False)), 3)
        self.assertEqual(count, 10000)

    def test_other_end_reasons_raise_stream_ended(self):
        for grund in ("deckel", "wandzeit", "widerruf", "laufende", "freigabe", "integration", "shutdown", "fehler"):
            body = row_line({"a": 1}) + row_line({"a": 2}) + end_line(grund, 2)
            self.use(FakeChan(cut(body, [20])))
            seen = []
            with self.assertRaises(self.b.StreamEnded) as cm:
                for r in self.b.etl_stream("erp", "q"):
                    seen.append(r)
            self.assertEqual(cm.exception.grund, grund)
            self.assertEqual(cm.exception.zeilen, 2)
            self.assertEqual(cm.exception.bytes, len(body))
            self.assertEqual(len(seen), 2)

    def test_missing_end_line_is_abgebrochen(self):
        body = row_line({"a": 1}) + row_line({"a": 2})
        self.use(FakeChan([body]))  # danach etl_end{eof}
        with self.assertRaises(self.b.StreamEnded) as cm:
            list(self.b.etl_stream("erp", "q"))
        self.assertEqual(cm.exception.grund, "abgebrochen")
        self.assertEqual(cm.exception.zeilen, 2)

    def test_partial_last_line_at_eof_is_abgebrochen(self):
        self.use(FakeChan([row_line({"a": 1}) + b'{"t":"end","grund":"fertig"}']))
        with self.assertRaises(self.b.StreamEnded) as cm:
            list(self.b.etl_stream("erp", "q"))
        self.assertEqual(cm.exception.grund, "abgebrochen")

    def test_eof_without_any_data_is_abgebrochen(self):
        self.use(FakeChan([]))
        with self.assertRaises(self.b.StreamEnded) as cm:
            list(self.b.etl_stream("erp", "q"))
        self.assertEqual(cm.exception.grund, "abgebrochen")

    def test_end_status_from_mediator(self):
        for status in ("abgebrochen", "grenze", "vertrag", "geschlossen"):
            self.use(FakeChan([row_line({"a": 1})], final={"status": status}))
            with self.assertRaises(self.b.StreamEnded) as cm:
                list(self.b.etl_stream("erp", "q"))
            self.assertEqual(cm.exception.grund, status)

    def test_refused_carries_code_and_retry_after(self):
        self.use(FakeChan(replies=[{"type": "etl_end", "status": "abgewiesen", "code": 429, "retry_after_s": 12}]))
        with self.assertRaises(self.b.StreamRefused) as cm:
            list(self.b.etl_stream("erp", "q"))
        self.assertEqual((cm.exception.code, cm.exception.retry_after), (429, 12))
        self.use(FakeChan(replies=[{"type": "etl_end", "status": "abgewiesen"}]))
        with self.assertRaises(self.b.StreamRefused) as cm:
            list(self.b.etl_stream("erp", "q"))
        self.assertEqual((cm.exception.code, cm.exception.retry_after), (None, None))

    def test_no_retry_on_refusal(self):
        chan = self.use(FakeChan(replies=[{"type": "etl_end", "status": "abgewiesen", "code": 429, "retry_after_s": 1}]))
        with self.assertRaises(self.b.StreamRefused):
            list(self.b.etl_stream("erp", "q"))
        self.assertEqual(chan.types().count(("etl_open", False)), 1)
        self.assertEqual(chan.types().count(("etl_next", False)), 1)

    def test_close_sends_close_and_consumes_reply(self):
        chunks = [row_line({"i": i}) * 3 for i in range(3)]
        chan = self.use(FakeChan(chunks))
        it = self.b.etl_stream("erp", "q")
        next(it)
        it.close()
        self.assertEqual(chan.types()[-1], ("etl_next", True))
        self.assertEqual(len(chan.inbox), 0, "die Antwort auf close muss gelesen sein")
        # das nächste call() liest seine eigene Antwort, nicht die alte
        res = self.b.call("kartei_find", {})
        self.assertEqual(res["content"][0]["text"], "{}")

    def test_break_out_of_for_loop_closes(self):
        chan = self.use(FakeChan([row_line({"i": i}) * 3 for i in range(3)]))
        for _row in self.b.etl_stream("erp", "q"):
            break
        gc.collect()
        self.assertEqual(chan.types()[-1], ("etl_next", True))

    def test_normal_end_and_refusal_send_no_close(self):
        chan = self.use(FakeChan([end_line("fertig")]))
        list(self.b.etl_stream("erp", "q"))
        self.assertNotIn(("etl_next", True), chan.types())
        chan = self.use(FakeChan(replies=[{"type": "etl_end", "status": "abgewiesen", "code": 409}]))
        with self.assertRaises(self.b.StreamRefused):
            list(self.b.etl_stream("erp", "q"))
        self.assertNotIn(("etl_next", True), chan.types())

    def test_protocol_violations(self):
        cases = {
            "unbekannter Zeilentyp": b'{"t":"cols","d":{}}\n',
            "kein JSON": b"das ist kein json\n",
            "d kein Objekt": b'{"t":"row","d":[1]}\n',
            "Zeile ohne Typ": b'{"d":{"a":1}}\n',
        }
        for name, line in cases.items():
            chan = self.use(FakeChan([line]))
            with self.assertRaises(self.b.StreamEnded, msg=name) as cm:
                list(self.b.etl_stream("erp", "q"))
            self.assertEqual(cm.exception.grund, "vertrag", name)
            # der Strom ist beim vermittler noch offen: das SDK schließt ihn
            self.assertEqual(chan.types()[-1], ("etl_next", True), name)

    def test_overlong_line_is_grenze(self):
        chan = self.use(FakeChan([b"x" * (self.b._MAX_LINE + 1)]))
        with self.assertRaises(self.b.StreamEnded) as cm:
            list(self.b.etl_stream("erp", "q"))
        self.assertEqual(cm.exception.grund, "grenze")
        self.assertEqual(chan.types()[-1], ("etl_next", True))

    def test_unexpected_frame_is_vertrag(self):
        self.use(FakeChan(replies=[{"type": "tool_result", "result": {}}]))
        with self.assertRaises(self.b.StreamEnded) as cm:
            list(self.b.etl_stream("erp", "q"))
        self.assertEqual(cm.exception.grund, "vertrag")

    def test_wrong_id_is_vertrag(self):
        chan = FakeChan()

        def answer(msg):
            if msg["type"] == "etl_next" and not msg.get("close"):
                chan.push({"type": "etl_chunk", "id": 999, "data_b64": ""})
            elif msg["type"] == "etl_next":
                chan.push({"type": "etl_end", "id": msg["id"], "status": "geschlossen"})

        chan.answer = answer
        self.use(chan)
        with self.assertRaises(self.b.StreamEnded) as cm:
            list(self.b.etl_stream("erp", "q"))
        self.assertEqual(cm.exception.grund, "vertrag")

    def test_exception_texts_are_fixed_and_carry_no_row_content(self):
        canary = "ROWCANARY-SDK"
        body = row_line({"geheim": canary}) + end_line("deckel", 1)
        self.use(FakeChan([body]))
        with self.assertRaises(self.b.StreamEnded) as cm:
            list(self.b.etl_stream("erp", "q"))
        self.assertNotIn(canary, str(cm.exception))
        self.assertNotIn(canary, repr(cm.exception))
        self.use(FakeChan(replies=[{"type": "etl_end", "status": "abgewiesen", "code": 429}]))
        with self.assertRaises(self.b.StreamRefused) as cm:
            list(self.b.etl_stream("erp", "q"))
        self.assertNotIn("Traceback", str(cm.exception))

    def test_unknown_end_reason_text_not_echoed(self):
        body = end_line("<script>CANARY</script>", 0)
        self.use(FakeChan([body]))
        with self.assertRaises(self.b.StreamEnded) as cm:
            list(self.b.etl_stream("erp", "q"))
        self.assertNotIn("CANARY", cm.exception.grund)
        self.assertNotIn("CANARY", str(cm.exception))

    def test_connection_loss_propagates_and_close_does_not_mask(self):
        chan = self.use(FakeChan([row_line({"a": 1}) * 2]))
        it = self.b.etl_stream("erp", "q")
        next(it)
        chan.inbox.clear()
        chan.recv = lambda n: b""  # Wächter weg
        it.close()  # darf nicht werfen


class ObjektKanal(FakeChan):
    def answer(self, msg):
        if self.replies:
            self.push({"id": msg["id"], **self.replies.pop(0)})


def bereit(n):
    return dict(type="objekt_bereit", laenge=n)


def stueck(data):
    return dict(type="objekt_chunk", data_b64=base64.b64encode(data).decode())


def ende(data):
    return dict(type="objekt_end", status="ok", bytes=len(data),
                sha256=hashlib.sha256(data).hexdigest())


@unittest.skipUnless(os.name == "posix", "Linux-Sandbox")
class ObjektTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.work = Path(tmp.name) / "work"
        self.work.mkdir()
        self.b = load_bootstrap()
        self.b._WORK = str(self.work)
        self.sdk = self.b._make_module("{}")
        self.ziel = self.work / "datei"

    def lesen(self, frames, ziel="datei"):
        self.b._chan = ObjektKanal(replies=frames)
        self.sdk.objekt_lesen("box", "a/b", ziel)

    def test_pull(self):
        part = b"x" * (256 << 10)
        data = part + b"y"
        self.ziel.mkdir()
        self.lesen([bereit(len(data)), stueck(part), stueck(b"y"), ende(data)], "datei/a")
        self.assertEqual((self.ziel / "a").read_bytes(), data)
        self.assertEqual(self.b._chan.sent, [
            dict(type="objekt_open", id=1, ablage="box", schluessel="a/b", richtung="lesen"),
            *[dict(type="objekt_next", id=1)] * 3])
        self.lesen([bereit(0), ende(b"")], "datei/a")
        self.assertEqual((self.ziel / "a").read_bytes(), b"")

    def test_fehler_atomar(self):
        self.ziel.write_bytes(b"alt")
        gross = b"x" * ((256 << 10) + 1)
        for name, frames in {
            "hash": [bereit(1), stueck(b"a"), ende(b"b")],
            "zu kurz": [bereit(2), stueck(b"a"), ende(b"a")],
            "zu lang": [bereit(0), stueck(b"a")],
            "bytes": [bereit(1), stueck(b"a"), dict(ende(b"a"), bytes=2)],
            "abbruch": [bereit(1), stueck(b"a"), dict(ende(b"a"), status="abgebrochen")],
            "eof": [bereit(1), stueck(b"a")],
            "fremde ID": [bereit(1), dict(stueck(b"a"), id=999), ende(b"a")],
            "stück": [bereit(len(gross)), stueck(gross), ende(gross)],
            "base64": [bereit(1), dict(stueck(b"a"), data_b64="!YQ=="), ende(b"a")],
            "URL": [dict(ende(b""), status="https://privat")],
            "extra": [dict(bereit(0), url="https://privat"), ende(b"")],
            "typ": [dict(bereit(0), laenge=False), ende(b"")],
            "grenze": [bereit((5 << 30) + 1)],
        }.items():
            with self.subTest(name=name):
                with self.assertRaises(self.sdk.ObjektFehler) as cm:
                    self.lesen(frames)
                self.assertEqual(cm.exception.status, "abgebrochen" if name in ("abbruch", "eof") else "vertrag")
                self.assertNotIn("https:", str(cm.exception))
                self.assertEqual(list(self.work.iterdir()), [self.ziel])
                self.assertEqual(self.ziel.read_bytes(), b"alt")

    def test_pfad(self):
        outside = self.work.parent / "a"
        outside.write_bytes(b"alt")
        (self.work / "link").symlink_to(self.work.parent)
        self.ziel.symlink_to(outside)
        (self.work / "innen").mkdir()
        for path in ["../a", "innen/../../a", str(outside), "/a", str(self.work / "b"),
                     "link/a", "datei", "innen//a", "./a", "", "a\\b"]:
            with self.subTest(path=path):
                with self.assertRaises(self.sdk.ObjektFehler):
                    self.lesen([bereit(0), ende(b"")], path)
                self.assertEqual(self.b._chan.sent, [])
                self.assertEqual(outside.read_bytes(), b"alt")
                self.assertTrue(self.ziel.is_symlink())

    def test_abweisung(self):
        for status in ("nicht_verfuegbar", "abgewiesen", "zu_gross", "fehler"):
            with self.assertRaises(self.sdk.ObjektFehler) as cm:
                self.lesen([dict(ende(b""), status=status, sha256="")])
            self.assertEqual(cm.exception.status, status)
            self.assertEqual(list(self.work.iterdir()), [])

    def test_schluessel_w7(self):
        path = Path(HERE).parents[1] / "laufkern/frame/testdata/objekt_schluessel.json"
        cases = json.loads(path.read_text(encoding="utf-8"))
        self.assertTrue(cases)
        for i, case in enumerate(cases):
            with self.subTest(i=i):
                raw = case.get("json")
                if raw is None:
                    raw = bytes.fromhex(case["hex"]).decode("utf-8", "surrogateescape")
                key = json.loads(raw)
                self.b._chan = ObjektKanal(replies=[bereit(0), ende(b"")])
                if case["ok"]:
                    self.sdk.objekt_lesen("box", key, "datei")
                    self.assertEqual(self.b._chan.sent[0]["schluessel"], key)
                else:
                    with self.assertRaises(self.sdk.ObjektFehler):
                        self.sdk.objekt_lesen("box", key, "datei")
                    self.assertEqual(self.b._chan.sent, [])

    def test_abbruch_mit_ausstehender_antwort(self):
        for phase in ("bereit", "chunk", "ende"):
            with self.subTest(phase=phase):
                self._kanal(phase)
                recv = self.b._recv

                def interrupt():
                    if len(self.b._chan.sent) == (1 if phase == "bereit" else 2):
                        self.b._recv = recv
                        raise KeyboardInterrupt
                    return recv()
                self.b._recv = interrupt
                with self.assertRaises(KeyboardInterrupt):
                    self.sdk.objekt_lesen("box", "a", "datei")
                self.assertEqual(self.b._chan.sent[-1], dict(type="objekt_close", id=self.b._objekt_id))
                self.assertFalse(self.b._chan.inbox)
                self.assertEqual(self.sdk.call("probe"), {"ok": True})
                self.assertEqual(list(self.sdk.etl_stream("db", "q")), [])
                self.sdk.objekt_lesen("box", "a", "datei")
                self.assertEqual(self.ziel.read_bytes(), b"")

    def _kanal(self, phase):
        class Kanal(FakeChan):
            beendet = False

            def answer(self, msg):
                typ = msg["type"]
                if typ == "objekt_open":
                    self.push(dict(bereit(0 if self.beendet else 1), id=msg["id"]))
                elif typ == "objekt_next":
                    if phase == "ende" or self.beendet:
                        self.push(dict(ende(b""), id=msg["id"]))
                        self.beendet = True
                    else:
                        self.push(dict(stueck(b"x"), id=msg["id"]))
                elif typ == "objekt_close":
                    if phase == "fremde_id":
                        self.push(dict(ende(b""), id=999))
                        return
                    if phase == "sendefehler":
                        raise BrokenPipeError
                    if not self.beendet:
                        self.push(dict(ende(b""), id=msg["id"], status="abgebrochen", sha256=""))
                        self.beendet = True
                elif typ == "tool_call":
                    self.push(dict(type="tool_result", id=msg["id"], result={"ok": True}))
                else:
                    super().answer(msg)
        self.b._chan = Kanal([end_line('fertig', 0)])

    def test_close_fehler_verdeckt_ausnahme_nicht(self):
        self._kanal("sendefehler")
        chan = self.b._chan

        def fehler():
            raise RuntimeError("ursprünglich")
        self.b._recv = fehler
        with self.assertRaisesRegex(RuntimeError, "ursprünglich"):
            self.sdk.objekt_lesen("box", "a", "datei")
        self.assertEqual(chan.sent[-1]["type"], "objekt_close")
        with self.assertRaises(ConnectionError):
            self.sdk.call("probe")

    def test_fremdes_ende_beim_abbruch_sperrt_kanal(self):
        self._kanal("fremde_id")
        recv = self.b._recv

        def unterbrechen():
            self.b._recv = recv
            raise KeyboardInterrupt

        self.b._recv = unterbrechen
        with self.assertRaises(KeyboardInterrupt):
            self.sdk.objekt_lesen("box", "a", "datei")
        with self.assertRaises(ConnectionError):
            self.sdk.call("probe")

    def test_abbruch_vor_erstem_byte(self):
        self._kanal("bereit")
        chan = self.b._chan
        recv = chan.recv

        def unterbrechen(n):
            chan.recv = recv
            raise KeyboardInterrupt

        chan.recv = unterbrechen
        with self.assertRaises(KeyboardInterrupt):
            self.sdk.objekt_lesen("box", "a", "datei")
        self.assertEqual(chan.sent[-1]["type"], "objekt_close")
        self.assertFalse(chan.inbox)
        self.assertEqual(self.sdk.call("probe"), {"ok": True})

    def test_abbruch_direkt_nach_endempfang(self):
        self._kanal("ende")
        recv = self.b._recv

        def unterbrechen():
            msg = recv()
            if msg["type"] == "objekt_end":
                self.b._recv = recv
                raise KeyboardInterrupt
            return msg

        self.b._recv = unterbrechen
        with self.assertRaises(KeyboardInterrupt):
            self.sdk.objekt_lesen("box", "a", "datei")
        self.assertEqual(self.b._chan.sent[-1]["type"], "objekt_next")
        self.assertEqual(self.sdk.call("probe"), {"ok": True})

    def test_unterbrochener_rahmen_sperrt_kanal(self):
        for stopp in (2, 4, 8):
            with self.subTest(stopp=stopp):
                self._kanal("bereit")
                chan = self.b._chan
                recv = chan.recv
                rest = stopp
                weitere_lesevorgaenge = 0

                def unterbrechen(n):
                    nonlocal rest, weitere_lesevorgaenge
                    if rest == 0:
                        rest = -1
                        raise KeyboardInterrupt
                    if rest < 0:
                        weitere_lesevorgaenge += 1
                        return recv(n)
                    daten = recv(min(rest, n))
                    rest -= len(daten)
                    return daten
                chan.recv = unterbrechen
                with self.assertRaises(KeyboardInterrupt):
                    self.sdk.objekt_lesen("box", "a", "datei")
                self.assertEqual(chan.sent[-1]["type"], "objekt_close")
                with self.assertRaises(ConnectionError):
                    self.sdk.call("probe")
                with self.assertRaises(ConnectionError):
                    list(self.sdk.etl_stream("db", "q"))
                with self.assertRaises(self.sdk.ObjektFehler):
                    self.sdk.objekt_lesen("box", "a", "datei")
                self.assertEqual(len(chan.sent), 2)
                self.assertEqual(weitere_lesevorgaenge, 0)

    def test_kein_close_nach_ende(self):
        for antwort in (dict(ende(b""), status="abgewiesen", sha256=""), ende(b"falsch")):
            with self.assertRaises(self.sdk.ObjektFehler):
                self.lesen([bereit(0), antwort])
            self.assertEqual([m["type"] for m in self.b._chan.sent], ["objekt_open", "objekt_next"])

    def test_ungueltige_namen_oder_zweite_oeffnung(self):
        self.b._chan = ObjektKanal(replies=[])
        for a,k in [("https://privat", "a"), ("box", "https://privat"), ("box", "../x"),
                    ("box", "ü"*129)]:
            with self.assertRaises(self.sdk.ObjektFehler):
                self.sdk.objekt_lesen(a, k, "datei")
        with self.b._objekt_lock, self.assertRaises(self.sdk.ObjektFehler) as cm:
            self.sdk.objekt_lesen("box", "a", "datei")
        self.assertEqual(cm.exception.status, "abgewiesen")
        self.assertEqual(self.b._chan.sent, [])


if __name__ == "__main__":
    unittest.main(verbosity=2)

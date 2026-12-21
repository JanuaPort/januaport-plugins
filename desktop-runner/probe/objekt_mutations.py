"""Aus desktop-runner im Linux-Prüfcontainer starten. Go-Overlays lassen den Baum unverändert."""
import concurrent.futures
import json
from pathlib import Path
import subprocess
import tempfile

BUCKET = "http"
SESSION = "objekt_session"
URL = "objekt_url"
GET = "BucketGET"
WAHL = "BucketWahl"
TABELLE = "BucketSperrtabelle"
STDIO = "ObjektStdio"
ROUTEN = "ObjektRouten"
CASES = [
    (BUCKET, "Control: bucketControl", "Control: nil", "BucketProduktiv"),
    (BUCKET, "return d.DialContext(ctx, network, addr)", "defer func(){d.Control=nil}(); return d.DialContext(ctx, network, addr)", "BucketProduktiv"),
    (BUCKET, ".Unmap().WithZone", ".WithZone", WAHL),
    (BUCKET, "ip.IsLoopback()", "false", WAHL),
    (BUCKET, "::/96", "::/128", TABELLE),
    (BUCKET, "fe80::/10", "fe80::/64", TABELLE),
    (BUCKET, "224.0.0.0/4", "224.0.0.0/8", TABELLE),
    (BUCKET, "ff00::/8", "ff00::/16", TABELLE),
    (BUCKET, ".Unmap().WithZone", ".WithZone", TABELLE),
    (BUCKET, 'WithZone("")', 'WithZone(a.Addr().Zone())', TABELLE),
    (BUCKET, "0.0.0.0/8", "0.0.0.0/32", WAHL),
    (BUCKET, "169.254.0.0/16", "169.254.0.0/32", WAHL),
    (BUCKET, "fd00:ec2::254", "fd00:ec2::255", WAHL),
    (BUCKET, "100.100.100.200", "100.100.100.201", WAHL),
    (BUCKET, "addr != target", "false", WAHL),
    (BUCKET, 'u.Scheme != "https"', "false", "BucketZiel"),
    (BUCKET, "hostKey(u.Hostname()) == hostKey(gateway)", "false", "BucketZiel"),
    (BUCKET, "return http.ErrUseLastResponse", "return nil", GET),
    (BUCKET, "DisableCompression: true", "DisableCompression: false", WAHL),
    (BUCKET, "DisableKeepAlives: true", "Proxy:http.ProxyFromEnvironment,DisableKeepAlives:true", WAHL),
    (BUCKET, 'req.Header.Set("Range", rng)', 'req.Header.Set("Authorization","Bearer jnpt_synthetic");req.Header.Set("Range",rng)', GET),
    (BUCKET, 'req.Header.Set("Range", rng)', 'req.Header.Set("X-Jnpt-Run-Token","RUN_SECRET");req.Header.Set("Range",rng)', GET),
    (BUCKET, 'req.Header.Set("Range", rng)', 'req.Header.Set("Cookie","a=b");req.Header.Set("Range",rng)', GET),
    (BUCKET, 'req.Header.Set("Range", rng)', "", GET),
    (BUCKET, 'req.Header.Set("Accept-Encoding", "identity")', "", GET),
    (BUCKET, "r.StatusCode == http.StatusPartialContent", "(r.StatusCode == 206 || r.StatusCode == 200)", GET),
    (BUCKET, "r.StatusCode == http.StatusPartialContent", "(r.StatusCode == 206 || r.StatusCode == 412)", GET),
    (BUCKET, 'r.Header.Get("Content-Range") == want', 'r.Header.Get("Content-Range") == want || r.Header.Get("Content-Range") == "bytes 0-3/5"', GET),
    (BUCKET, 'r.Header.Get("Content-Range") == want', 'r.Header.Get("Content-Range") == want || r.Header.Get("Content-Range") == "bytes 0-4/6"', GET),
    (BUCKET, 'len(r.Header.Values("Content-Range")) == 1', "true", GET),
    (BUCKET, "&netzFehler{err}", "err", "BucketFehlertext"),
    (BUCKET, "resp, err := client.Do(req)", "resp, err := client.Do(req); if err!=nil{resp,err=client.Do(req)}", STDIO + "/fehler"),
    (SESSION, "s.dienst.melden(e)", "s.dienst.melden(e);s.dienst.melden(e)", STDIO + "/beide"),
    (SESSION, "if s.verwendet[v.ID]", "if false", STDIO + "/ok"),
    (SESSION, "err := frame.Write(s.writer, v)", 'if m,ok:=v.(frame.ObjektEnd);ok{m.SHA256="X-Amz-Signature";v=m};err:=frame.Write(s.writer,v)', STDIO + "/fehler"),
    ("sandbox_docker", "return res\n}", 'res.Log+="X-Amz-Expires";return res\n}', "ObjektProduktiv"),
    ("sandbox", 'slices.Contains(p.DeclaredTools, "etl_objekt_url")', "true", "ObjektProduktiv"),
    (URL, "!bis.After(time.Now())", "false", ROUTEN),
    (URL, 'v.Methode != "GET"', "false", ROUTEN),
    (URL, "len(v.Kopf) != 2", "false", ROUTEN),
    (URL, "!transferID.MatchString(v.ID)", "false", ROUTEN),
    (SESSION, "s.beendet || id == s.id", "s.beendet || id < 0", STDIO + "/kopf"),
    ("sandbox_docker", "defer stream.abschluss()", "", STDIO + "/ende"),
    (BUCKET, "client.CloseIdleConnections()", "", "BucketAbbruchBeimAufbau"),
    (URL, "len(fields) != 6", "false", ROUTEN),
    (BUCKET, "time.AfterFunc(idle, cancel)", "time.AfterFunc(time.Hour, cancel)", STDIO + "/langsam"),
    (BUCKET, "r.ContentLength < 0", "true", GET),
    (BUCKET, '"bytes 0-"', '"bytes 1-"', GET),
    (BUCKET, '"bytes 0-"', '"items 0-"', GET),
    (BUCKET, "DisableKeepAlives: true", "DisableKeepAlives: false", WAHL),
    (BUCKET, "u.User != nil", "false", "BucketZiel"),
    (BUCKET, 'u.Fragment != ""', "false", "BucketZiel"),
    (URL, "bis.UTC().Format(time.RFC3339) != v.Bis", "false", ROUTEN),
    (URL, "context.Background(), time.Second", "context.Background(), 5*time.Second", STDIO + "/meldung"),
    ("sandbox", "r.Log = res.Log", 'r.Log = res.Log + "X-Amz-Signature"', "ObjektProduktiv"),
    (BUCKET, 'req.Header.Set("If-Match", v.Kopf["If-Match"])', "", GET),
    (BUCKET, 'req.Header.Set("If-Match", v.Kopf["If-Match"])', 'req.Header.Set("If-Match", "*")', GET),
    (BUCKET, 'rng != "bytes=0-"+strconv.FormatInt(v.Laenge-1, 10)', "false", "BucketZiel"),
    (BUCKET, "int64(n) > b.rest", "false", STDIO + "/lang"),
    (BUCKET, "err == io.ErrUnexpectedEOF", "false", STDIO + "/kurzFest"),
    (BUCKET, "n, err := b.body.Read(p)", "n, err := b.body.Read(p); if err==io.EOF && n==0 && b.rest>0 {return 1,nil}", STDIO + "/kurz"),
    (URL, "v.Laenge <= 0", "false", "ObjektForm"),
    (URL, "v.Laenge > frame.MaxObjektBytes", "false", "ObjektForm"),
    (URL, "leer.Laenge != 0", "false", "ObjektForm"),
    (URL, "!transferID.MatchString(leer.ID)", "false", "ObjektForm"),
    (URL, '!objektETag.MatchString(v.Kopf["If-Match"])', "false", "ObjektForm"),
    (SESSION, "if v.Laenge == 0 {", "if false {", "ObjektLeerSDK"),
    (SESSION, "if v.Laenge == 0 {", 'if v.Laenge == 0 {d.bucket("fremd.invalid:443")', "ObjektLeerSDK"),
    (SESSION, 'strings.NewReader("")', 'strings.NewReader("a")', "ObjektLeerSDK"),
    (SESSION, "s.dienst.melden(e)", "if e.Bytes != 0 {s.dienst.melden(e)}", "ObjektLeerSDK"),
    ("sandbox_docker", "return res\n}", 'res.Log+="5d41402abc4b2a76b9719d911017c592";return res\n}', "ObjektProduktiv"),
    ("sandbox", "r.Log = res.Log", 'r.Log = res.Log + "5d41402abc4b2a76b9719d911017c592"', "ObjektProduktiv"),
]


def check(case):
    name, before, after, test = case
    source = Path("internal/client", name + ".go").resolve()
    body = source.read_text()
    prefix = ""
    if name == BUCKET:
        start = body.index("var errBucketZiel")
        prefix, body = body[:start], body[start:]
    assert body.count(before) == 1, before
    with tempfile.TemporaryDirectory() as tmp:
        mutant = Path(tmp, "mutant.go")
        mutant.write_text(prefix + body.replace(before, after))
        overlay = Path(tmp, "overlay.json")
        overlay.write_text(json.dumps({"Replace": {str(source): str(mutant)}}))
        pattern = "^Test" + test.replace("/", "$/^") + "$"
        result = subprocess.run(
            ["go", "test", "-race", "-vet=off", "-count=1", "-overlay", str(overlay),
             "-run", pattern, "./internal/client"], stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT, text=True, timeout=90)
        red = result.returncode == 1 and "--- FAIL: Test" + test.split("/")[0] in result.stdout
        print("ROT" if red else "FEHLER", test, before, "=>", after, flush=True)
        if not red:
            print(result.stdout)
        return red


if __name__ == "__main__":
    with concurrent.futures.ThreadPoolExecutor(max_workers=3) as pool:
        if not all(list(pool.map(check, CASES))):
            raise SystemExit(1)

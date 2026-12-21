# #2067 P0 · 1 GiB über ETL und stdio

**Bestehende Rahmen beibehalten.** Am 21.12.2026 lag der langsamste
Prozesslauf mit 159,91 MiB/s über dem Stoppwert von 50 MiB/s.
Median 162,07 MiB/s. Kein Anlass aus dieser Messung für binäre Rahmen.
Die Leistung im vollständigen Rootless-Pfad bleibt offen.

## Messreihe

Beginn der Vorprobe in MEZ. CPU-Zeiten in Sekunden einschließlich Systemzeit.
100 % entsprechen einem logischen Prozessor. MiB/s = 1024 / Wandsekunden.

| Lauf | Uhrzeit | Grundlast Windows | Wand s | MiB/s | Go CPU s | Python CPU s | CPU zusammen | Empfang in Byte | SHA-256 |
|---|---|---:|---:|---:|---:|---:|---:|---:|---|
| 1 | 14:41:44 | 16 % | 6,4036 | 159,91 | 6,5036 | 2,9630 | 147,83 % | 1 073 741 824 | stimmt |
| 2 | 14:41:52 | 9 % | 6,3184 | 162,07 | 6,5030 | 2,9944 | 150,31 % | 1 073 741 824 | stimmt |
| 3 | 14:42:01 | 22 % | 6,1985 | 165,20 | 6,3401 | 2,9455 | 149,80 % | 1 073 741 824 | stimmt |

Soll- und Istwert in allen drei Läufen
`a033033ef11e10ec74def89cd27004f844c43009ac057245a38220e7a12479e8`.
Go hasht vor der Messung die nummerierten NDJSON-Zeilen samt Endsatz.
Python hasht nach Base64-Dekodierung fortlaufend alle 4096 Stücke.
Der Läufer vergleicht Quittung, Stückzahl, Länge und Hash, zusätzlich
Strombericht (Bytes, fertig) und Prozessende. Keine auffälligen Ausreißer
(Spanne 5,29 MiB/s), alle Werte behalten. Die Grundlast ist eine Stichprobe
von Win32_PerfFormattedData_PerfOS_Processor (_Total) vor docker run.
Ein paralleler Go-Test ist möglich. Die Stichprobe erlaubt keine Zuordnung
der Last und erfasst keine Spitzen während der Übertragung.

## Reproduktion in PowerShell ab Repo-Wurzel

Windows 11, Ryzen 9 9950X, Docker Desktop Linux-VM mit 32 CPUs und
49 270 272 000 Byte RAM, SecurityOptions seccomp/builtin, kein Rootless.
Go 1.27.0 windows/amd64 mit Linux-Ziel und lokalem laufkern aus 7aec930.
Python 3.12.16 aus lokalem python:3.12-slim, Image-ID
`sha256:b18b261e1b4974b4f321451ad5251ded85abb22c2b8b262da527dda1d031ab30`.

```powershell
Set-Location desktop-runner/spike/2067-p0
./run.ps1 run run run profile
go tool pprof -top -cum -nodecount=60 probe cpu.pprof
./test.ps1 -Mutieren
```

Je docker run ein mit --rm entfernter Container, UID/GID 65532,
--network none, alle Fähigkeiten abgegeben, no-new-privileges. Läufer und
Job teilen den Container und den Spike-Mount. Die Messuhr läuft von vor
Start des Python-Kinds bis nach Wait, einschließlich Import, Pulls, Rückgabe
und Beenden. CPU des Läufers über getrusage als Differenz, Kind über
ProcessState. Containerstart, Sollhash und abschließender Vergleich liegen
außerhalb. Der Fake-Kern liefert am etl.Opener eine HTTP-200-Antwort aus
dem RAM. Ein 256-KiB-Stück entspricht 349 528 Base64-Bytes vor JSON.
Der Füllbereich ist wiederverwendet, die Zeilen unterscheiden sich per Index.

**Geltungsbereich** Zwei Linux-Prozesse mit echten stdin/stdout-Pipes.
Der Python-Job fordert Stücke selbst an und nutzt die SDK-Rahmenfunktionen
mit einer stdio-Brücke. Er verarbeitet die Rohbytes vor der fachlichen
Zeilenzerlegung des Generators etl_stream. Es fehlen insbesondere
Docker-Attach, Wächter, Job-Handshake, Rootless-Isolation, echte HTTP/TLS-
und Speicherlatenz. Die Produktionsprüfung auf Rootless bleibt unverändert.

## Wo CPU-Zeit anfällt

| Python process_time in s | Base64 | JSON lesen | SHA-256 |
|---|---:|---:|---:|
| 1 | 0,890 | 0,687 | 0,421 |
| 2 | 0,892 | 0,704 | 0,426 |
| 3 | 0,899 | 0,696 | 0,422 |

Die drei Abschnitte wurden im Job je Stück gemessen (JSON einschließlich
Endrahmen). Base64 und JSON zusammen beanspruchen rund 54 % der Python-CPU,
der Hash rund 14 %. Messaufrufe und restliche Arbeit sind im Gesamtlauf enthalten.

Separater Go-Profildurchlauf mit gleicher Prüfsumme, Grundlast 13 %,
5,9404 s, 172,38 MiB/s, Go 5,5768 und Python 2,9745 CPU-s.
pprof erfasste 3,25 s Samples. Kumulative Anteile daran sind 29,54 %
frame.Write, 14,46 % json.Marshal (in Write enthalten), 8,31 %
base64.EncodeToString und 26,15 % runtime.gcBgMarkWorker.
Anteile überlappen und decken nur einen Teil der gemessenen CPU-Zeit ab.
Der schnellere Profillauf gehört nicht zur Dreierreihe.

**Interpretation** Die Kodierung kostet auf beiden Seiten messbar CPU.
Weniger Kopien könnten zusätzlich die GC-Arbeit senken. Ein Gewinn durch
andere Stückgrößen oder ein binäres Format lässt sich daraus nicht beziffern.
Gemessen wurde ausschließlich das bestehende Pull-Verfahren mit 256 KiB.

## Adapter und Invarianten auf 7aec930

- Laufkern und stdio über laufkern/run.go:60,110,132,134,153 (Run, handle,
  etl), laufkern/kanal/stdio.go:18,23 (New), laufkern/frame/frame.go:119,133
  (Write, Read) und laufkern/frame/decode.go:24 (Decode).
- laufkern/etl/etl.go:49,225,271,277,403,425,442,503,529,537
  (New, next mit Base64, readChunk, Report, Shutdown, etlOpen, etlNext,
  Schreiben, ETL), Stückgrenze laufkern/frame/etl.go:15.
- script-runner/sandbox/bootstrap.py:38,56,66 (_send, _recv_exact, _recv).
  Anforderung und Dekodierung nach :163,173,186. Die Socket-Methoden
  sind an Pipes gebunden. Der JSON-Zeitmesser ruft das originale json.loads auf.
- Vergleich mit dem Produktweg in desktop-runner/internal/client/
  engine.go:817,992 (Zeitplan und Ad-hoc), sandbox.go:123,280,287,288
  (Werkzeugweg, Deklaration und Vertrag), http.go:872 (Geräte-Opener),
  sandbox_docker.go:41,101,142,156,159,160,167,217 (Netz, stdioRun und
  Komposition). Alternative über script-runner/internal/mediator/run.go:123,
  internal/guard/guard_linux.go:326,353,373,387 und waechter-rs/src/lauf.rs:176,222.

PO-Entscheid und Ilka c-7886312523 gelten für W2. Objekt-URLs gehören zum
Linux-Läufer. Der Spike übergibt dem Job synthetische Daten und Messparameter.
Es gibt hier keine URL-Ausstellung oder Bucket-Verbindung.
O1 (Minimum aus 120 s und Restfrist, mindestens 30 s), O2 (Range, BadDigest,
zweites PUT auf beiden Speichern), O3 (eigener Client ohne Gateway-Ausweise,
Host- und Wählprüfung bei jedem Connect) und O4 (Reservierung etl_ samt
Normalisierung und Bestandsprüfung) bleiben Gegenstand der Produktarbeit.
Keine Sicherheitsabnahme durch diese Messung. Die Suche nach etl_objekt_url,
etl-objekt, checkReservedName, isEtlBestandName, signatureAge und X-Amz-Expires
ergab im Ausgangsstand keine Treffer. Keine Produktinvariante geändert.

## Negativtests und Mutationen

test.ps1 überträgt je zwei echte Stücke über denselben Adapter. Der Job
entfernt vor der Quittung ein Byte (short) oder kippt ein Bit (flip).
Beide Abweisungen waren vor und nach der Mutation grün. Ohne Längenprüfung
wurde der Test rot, weil erst der SHA-Vergleich anschlug. Ohne SHA-Prüfung
wurde der Test rot, weil der gleich lange beschädigte Strom durchging.
Die Probe restaurierte main.go bytegenau im finally. Keine Produktsperre
geändert oder für den Test ausgeschaltet. go vet ./... im Spike mit GOOS=linux
und CGO_ENABLED=0 war erfolgreich.

## Repo-weite Fundstellen

git grep -nE auf 7aec930, einschließlich Doku, Tests, alternativer Adapter
und sachfremder Worttreffer. Je Datei folgen alle Zeilennummern.

```text
etl_|ETLScope|ETLChunk|ETLNext|ETLOpen|ETLEnd|etl\.New|stdioRun\(|kanal.New\(|streamOpener|executeSandbox\(|--network(=| |", ")none|256 KiB|Rahmenkanal|etl-objekt|checkReservedName|isEtlBestandName|signatureAge|X-Amz-Expires

.github/workflows/bing-webmaster-release.yml:147
.github/workflows/bing-webmaster.yml:39
.github/workflows/ebics-abholer.yml:77
.github/workflows/google-reporting-release.yml:146
.github/workflows/google-reporting.yml:39
.github/workflows/linkedin-seite-release.yml:146
.github/workflows/linkedin-seite.yml:39
.github/workflows/script-runner.yml:96
ARCHITEKTUR.md:5,16
bing-webmaster/README.md:97
bing-webmaster/tests/test_release_workflow.py:128
box/docker-compose.script-runner.yml:32
desktop-runner/CHANGELOG-linux.md:38
desktop-runner/CHANGELOG.md:508
desktop-runner/CLAUDE.md:24,237,555,972,1486,1488,1508,1511
desktop-runner/contract/contract_test.go:619
desktop-runner/contract/README.md:88,97,98,101,339,436
desktop-runner/internal/client/container_linux_test.go:135
desktop-runner/internal/client/engine.go:817,992
desktop-runner/internal/client/http.go:865,867,872
desktop-runner/internal/client/image_besen_linux_test.go:70
desktop-runner/internal/client/sandbox_docker.go:41,101,142,159,160,167
desktop-runner/internal/client/sandbox_linux_test.go:225,444,458,700,877,878
desktop-runner/internal/client/sandbox.go:98,123,196,287,288
desktop-runner/internal/client/strom_linux_test.go:29,37,38,92,170,175,179,187,247,266
desktop-runner/internal/fenster/umschlag_test.go:84,89
desktop-runner/internal/fenster/umschlag.go:33
desktop-runner/probe/sandbox_mutations.py:57,59,94
desktop-runner/probe/strom.md:10,19,32
desktop-runner/probe/strom.py:6
desktop-runner/README.md:80,241,316,1363,1369,1374
desktop-runner/RUNBOOK-linux.md:145,151
ebics-abholer/CLAUDE.md:90
ebics-abholer/README.md:294
ebics-abholer/tests/image.sh:11,197,256
google-reporting/tests/test_release_workflow.py:128
laufkern/CLAUDE.md:19,25,49,63,64,72,73,75
laufkern/etl/etl_test.go:33,41,42,74,75,88,89,90,100,102,103,123,128,130,131,132,148,150,163,165,177,178,179,248,250,284,319,320,323,324,328
laufkern/etl/etl.go:1,50,145,152,153,154,176,177,182,189,194,221,252,271,315,348,398,400,440,449,452,469,477,480,501,504,507,514,538
laufkern/frame/decode.go:44,45,46,47,70,71,72,73
laufkern/frame/etl.go:7,11,13,15,16,18,19,20,23,34,36,44,45,46,52,53,54,60,63
laufkern/frame/frame.go:27,28,40,41,42,43,44
laufkern/run_test.go:43,58,59,85,112,121,150
laufkern/run.go:28,132,134,169,184,185
linkedin-seite/tests/test_release_workflow.py:128
script-runner/CHANGELOG.md:155,157,159,162,163,165,172,174,178,343
script-runner/CLAUDE.md:87,88,91,150,151,152,153,187,500,506,507,511,513,514,515,517,530,532,533,541,553,561,562,567,568,569,570,572,577,579
script-runner/contract/golden/end_refused_input.json:14
script-runner/contract/golden/frame_etl_chunk.json:2
script-runner/contract/golden/frame_etl_end.json:2
script-runner/contract/golden/frame_etl_next.json:2
script-runner/contract/golden/frame_etl_open.json:2
script-runner/contract/README.md:74,271,279,280,287,288,292,293,294,295,297,301,302,307,313,314,316,317,318,319,322,342,354,359,364,365,366,415
script-runner/contract/waechter.md:39,65
script-runner/docker-compose.yml:32
script-runner/internal/contract/contract.go:178
script-runner/internal/frame/etl_test.go:39,41,42,43,46,47,48,51,52,60,66,81,85,86,88,90,96,97,99,100,106,116,121
script-runner/internal/guard/etl_linux_test.go:36,37,39,57,58,59,60,62,71,81,84,88,90,91,96,97,99,100,102,110,123
script-runner/internal/guard/etl_python_linux_test.go:22,23,24,42,48,63,77,78,81,83,84,87,90,94,115
script-runner/internal/guard/guard_linux.go:326,353,373,387
script-runner/internal/guard/stdio_linux.go:70
script-runner/internal/mediator/etl_test.go:27,38,45,60,103,112,124,125,128,139,145,149,151,156,160,169,178,180,309,320,322,323,368,369,380,391,394,396,403,410,420,475,482,504,531,556,558,587,590,593,612,615,617,636,645,652,662,667,670,690,696,701,734,738,756,766,776,777,787,802,806,816,836,842,848,925,927,929,1001,1002,1046,1047,1069,1070,1105,1107,1134,1185,1239,1250,1252,1264,1266
script-runner/internal/mediator/etl.go:22
script-runner/internal/mediator/laufkern_test.go:50,56
script-runner/internal/mediator/run.go:123
script-runner/probe/etl_test.go:24,82,115
script-runner/probe/measure-libs.sh:45
script-runner/probe/probe_test.go:267
script-runner/probe/scripts/etl_probe/jnpt-script.yaml:1,2,7
script-runner/probe/scripts/etl_probe/main.py:11
script-runner/README.md:20,87,159,162,163,167,176,184,202
script-runner/sandbox/bootstrap.py:5,6,34,92,93,141,144,146,160,161,162,163,173,176,178,219,242
script-runner/sandbox/sdk_test.go:38
script-runner/sandbox/test_etl_sdk.py:3,5,67,69,74,76,104,113,115,117,118,119,125,129,132,134,140,143,146,148,156,160,169,178,180,187,193,200,204,206,208,210,214,216,217,218,223,226,234,237,241,242,243,245,246,258,261,266,268,273,280,281,282,283,288,296,299,301,308,314
script-runner/waechter-rs/src/draht.rs:16,17,18,19
script-runner/waechter-rs/src/lauf.rs:176,222
```

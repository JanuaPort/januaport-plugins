# Objektlesen über den Linux-Läufer

Der [Serververtrag 7](../desktop-runner/contract/README.md#server-vertrag-7)
beschreibt die Geräterouten. Die folgende Aufgabenteilung gilt für Fassung 2
von #2067. Der Kern entscheidet über Rechte und Budget. Der Läufer überträgt
den Inhalt in die netzlose Sandbox.

## Vor dem GET

Der Job nennt beim Öffnen Ablage und Schlüssel. Der Läufer fordert mit
Geräteausweis und Lauf-Token die Freigabe an. Dafür braucht der signierte
Sandbox-Pin `etl_objekt_url`. Veröffentlichen Sie keine Schlüssel mit
Personendaten. Der Schlüssel kann im Audit stehen.

Nach den Zugangsprüfungen und der Protokollierung der Absicht fragt der
Kern selbst den Speicher mit einem signierten HEAD ab. Dafür genügt
`s3:GetObject`. Derselbe Unterzeichner und derselbe Zugriff auf das
Geheimnis dienen HEAD und GET. Die Anfrage hat eine Zeitgrenze und folgt
keiner Umleitung. Nur HTTP 200 mit gültiger, nicht negativer Content-Length
und genau einem starken, begrenzt langen ETag in Anführungszeichen aus
druckbarem ASCII ist brauchbar. Bei 403 und 404 antwortet der Kern
einheitlich mit 403. Bei sonstigen HEAD-Fehlern antwortet er mit 503.

Der Kern hält während des Netzwerkaufrufs keine laufübergreifende Sperre.
Anschließend prüft und bucht er Anzahl und Bytes atomar gegen das
Restbudget des Laufs. Er bucht die tatsächliche Größe aus HEAD. Die
Obergrenzen sind 5 GiB je Objekt und 1000 Objekte je Lauf. Bei
Überschreitung einer Grenze oder des Restbudgets folgt 413 ohne URL.
Vor der Signatur prüft der Kern Freigabe, Klasse, Privacy und Widerruf
erneut und berechnet die Restdauer neu. Unter 30 Sekunden lehnt er ab.
Die URL gilt höchstens 120 Sekunden.

## Inhalt mit Länge N größer null

Der Kern signiert den Host, `If-Match` mit dem ETag aus HEAD und
`Range: bytes=0-(N-1)`. Für fünf Bytes lautet der Bereich `bytes=0-4`.
Die Liste der signierten Köpfe lautet `host;if-match;range`. Der Läufer
sendet beide gelieferten Werte unverändert an den Speicher. Hat sich der
ETag seit HEAD geändert, liefert der Speicher 412. Der Läufer bricht ab
und wiederholt den GET nicht.

Nur HTTP 206 mit genau einem passenden Content-Range und exakt N
Nutzbytes kann zu `ok` führen. Bei fünf Bytes lautet der Antwortkopf
`Content-Range: bytes 0-4/5`. Der Job erhält die Länge, auf Abruf die
Stücke und am Ende die Bytezahl sowie SHA-256. URL und ETag bleiben
außerhalb von Job, Protokoll und Ergebnis.

## Leere Datei

Ein leeres Objekt zählt einmal und verbraucht null Bytes. Der Kern
protokolliert die Ausstellung und liefert ausschließlich `transfer_id`
und `laenge: 0`. Der Läufer öffnet keine Speicherverbindung. Auf
`objekt_bereit` mit Länge null folgt beim ersten `objekt_next` direkt
`objekt_end` mit `ok`, null Bytes und dem SHA-256 der leeren Eingabe
`e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`.
Das SDK prüft Länge und Hash und übernimmt die leere Datei atomar.

## Ergebnis und Abnahme

Der Läufer sendet einmal je Transfer-ID einen Beleg an den Kern. Dieser
weist bei `ok` eine abweichende Bytezahl zurück. Der Beleg verändert
das Budget auch bei Abbruch oder Ausfall der Meldung nicht.

Prüfen Sie vor der Freigabe jeder Ablage HEAD, Bereich und bedingtes GET
nach dem [Runbook](../desktop-runner/RUNBOOK-linux.md#objekte-lesen).
Bei der Gegenprobe muss der falsche ETag selbst korrekt signiert sein.
Sonst kann bereits die Signaturprüfung mit 403 abbrechen, bevor der
Speicher `If-Match` prüft.

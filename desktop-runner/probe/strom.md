# BOX-Abnahme zum Linux-Rohstrom (#2066 P4)

Den Ablauf einmal mit rootless Docker und einmal mit rootless Podman
ausführen. Jeweils nur einen Läufer starten. Den lokalen Testkern mit P2a
und P2b verwenden und den Linux-Läufer nach der [Anleitung](../README.md#linux-server-modus)
koppeln. Im ersten Heartbeat müssen Vertrag 7 und `rootless` stehen.

1. Im Testkern eine synthetische SQL-Abfrage ohne Parameter freigeben.
   Für den ersten Lauf die Zeilenzahl vorher festlegen. Das Ergebnis soll
   größer als 256 KiB sein, damit mehrere Abrufe nötig sind.
2. [strom.py](strom.py) als `main.py` mit folgender `jnpt-desktop.yaml` in
   ein Testpaket legen. Die Python-Laufzeit kommt aus dem Sandbox-Image.

   ```yaml
   name: stromprobe
   description: BOX-Test einer synthetischen ETL-Abfrage
   entry: main.py
   python: python.zip
   tools: [etl_stream]
   timeout_s: 120
   input_schema:
     type: object
     required: [integration, query_id, erwartet]
     properties:
       integration: {type: string}
       query_id: {type: string}
       erwartet: {type: integer, minimum: 0}
   ```

3. Als Sandbox-Pin auf dem gekoppelten Gerät mit freigegebenem
   Script-Runner-Digest und Go-Wächter veröffentlichen. Im signierten
   Manifest `declared_tools: ["etl_stream"]` prüfen. Einen normalen
   Ad-hoc-Auftrag starten. Die folgenden Beispielwerte anpassen.

   ```json
   {"integration":"test_sql","query_id":"test_zeilen","erwartet":25000}
   ```

4. Im Ergebnis `ok`, `stream.status = fertig`, positive Bytezahl und die
   erwartete Zeilenzahl prüfen. Das Log enthält nur die Zählmeldung.
   Keine Rohdaten, Zugangsdaten oder Header in die Abnahme kopieren.
5. Für die Gegenprobe die Freigabe der Testabfrage entziehen und neu
   starten. Erwartet werden eine Abweisung und der Status `abgewiesen`.
   [Wartezeit beachten](../RUNBOOK-linux.md#rohstrom). Danach die Abfrage
   erneut freigeben und bei einem längeren Lauf während der Übertragung
   die Abfragefreigabe entziehen. Das Skript fängt den Abbruch ab.
   Der Kern muss trotzdem `error/stream` ausweisen. Die Testfreigabe
   anschließend in den Ausgangszustand zurückversetzen.

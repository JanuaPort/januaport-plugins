"""BOX-Abnahme für eine freigegebene synthetische Abfrage ohne Parameter."""

import januaport

try:
    count = sum(1 for _ in januaport.etl_stream(
        januaport.input["integration"], januaport.input["query_id"]
    ))
except januaport.StreamRefused as exc:
    januaport.log("Abgewiesen", exc.code, "Wartezeit in Sekunden", exc.retry_after)
except januaport.StreamEnded:
    # Absichtlich abfangen, damit BOX die Umwertung im Kern prüfen kann.
    januaport.log("Strom unvollständig")
else:
    if count != januaport.input["erwartet"]:
        raise ValueError("Unerwartete Zeilenzahl")
    januaport.log("Vollständig empfangene Zeilen", count)

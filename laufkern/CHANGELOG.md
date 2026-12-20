# Änderungen am Laufkern

## Unveröffentlicht

- #2066 P1b verschiebt Stromsitzung, Pull und Endsatzprüfung nach `laufkern/etl`.
  `StreamReport` und die Statuswerte gehören jetzt zum Laufkern.
- #2066 P1a verschiebt Lock-Prüfung, Wheel-Plan, Entpacken, Cache,
  Grundcodes und Tests aus dem Skript-Läufer nach `laufkern/libs`.
  Die Drahtwerte bleiben gleich.

# CLAUDE.md — internal/oberflaeche

Reine Fachlogik zu `jnpt.element` (JanuaPort/januaport#1919, D1). Importiert weder `client` noch `platform`, kennt kein
Windows und kein Netz. Den Leser des Fensters stellt `platform.LiesFenster`, den Ablauf `client/element.go`.

## Schnittstelle

| Aufruf | Zweck |
|---|---|
| `Lesen(bytes)` | Strenger Leser für `oberflaeche.json` (Schema `{"version":1,"elemente":{name:{fenster,art,kennung,klasse,beschriftung}}}`, 64 KiB, 200 Einträge, keine unbekannten oder doppelten Schlüssel, kein `null`, nichts danach). |
| `Suche(Lesung, Eintrag)` | Alle Elemente, die **jedes gesetzte Feld** exakt treffen. Kein Muster, keine Ähnlichkeit, keine Lage. |
| `Aufbau(Tabelle, Lesung, Ziel)` | Gefilterter Fensteraufbau als JSON (Feld `oberflaeche` des Berichts). |
| `EingabeTexte(raw)` | Zeichenketten und Zahlen der Laufeingabe für den Abgleich. |
| `TypAusUIA`, `IstDatenbehaelter`, `NameZaehltZumAbgleich` | Regeln, die der Adapter beim Lesen braucht. |

`Lesung.Vergleich` (Feldwerte, Listen- und Tabellenzeilen, Fenstertitel) verlässt das Paket nie.

## Regeln (SEC L2, L3, L10)

- **Treffer:** genau einer, nur bei vollständig gelesenem Baum ohne Hinweisfenster (Urteil in `client`). Titelleiste,
  Systemmenü, Bildlaufleisten und Inhalte von Listen, Bäumen, Tabellen, Auswahlfeldern sind nicht suchbar.
- **Beschriftung** nur bei knopf, menuepunkt, kontrollkaestchen, optionsfeld, registerkarte, mit Form (höchstens 60
  Zeichen, einzeilig, keine Ziffernfolge ab 3, keine Adresse) und ohne Treffer im Abgleich. Beim eingabefeld nur, wenn
  der Name wörtlich als Beschriftung eines eingabefeld-Eintrags in der Tabelle steht; bei allen anderen Arten nie.
  Sonst `[Beschriftung entfernt]`.
- **Eigene Beschriftung:** Gleicht der Name dem vorhergehenden Text oder weicht er bei Elementen mit Handle vom
  Fenstertext (ohne `&`) ab, zählt er nicht, auch nicht für die Suche.
- **Abgleich** (Wörter ab 3 Zeichen, ohne Groß/Klein): Feldwerte, Zeilen, Titel (Name der Wurzel bei
  jedem Typ und ihr Fenstertext), Laufeingabe, Kontoname. Unvollständig gelesen heißt: alle Beschriftungen weg, die nicht in der Tabelle stehen.
- **Ausnahme für Tabellentexte:** Texte, die wörtlich in der geprüften Tabelle stehen, sind vom Abgleich und von der
  Ziffern- und Adressregel ausgenommen. Sie steht an genau einer Stelle (`case suchbar(a) && bekannt[s]` in
  `aufbau.go`). SEC hat zugestimmt (c-7942537532).
- **Kennung/Klasse** außerhalb `[A-Za-z0-9_.:-]`, über 128 Zeichen oder gleich dem Fensterhandle: `[variabel]`; trifft nie (Ausgabe einer Tabellenkennung: siehe unten).
- **Kennung in der Ausgabe** (#2163, `kennung.go`; die Suche nutzt diese Stufe nicht): Steht sie wörtlich als `kennung`
  in der Tabelle, bleibt sie, **vor jeder anderen Regel und nie ersetzt** (auch bei unvollständigem Vergleich,
  Ziffernfolge, Treffer oder wenn sie dem Fensterhandle gleicht; die Suche wertet den Handle-Fall weiter als Marke),
  sonst erkennt der Kern das belegte Ziel nicht. Im Hinweisfenster haben Nicht-Knöpfe weiter keine Kennung. Sonst `[variabel]`, wenn der Vergleich unvollständig ist, wenn sie vier Ziffern am Stück
  hat (außer rein numerisch bis 65535, Win32-Nummer) oder wenn eines ihrer Wörter im Abgleich steht. Wörter der
  Kennung: Teile zwischen Trennzeichen, ungetrennt und an Groß-/Klein- sowie Buchstabe/Ziffer-Grenzen, ab 3 Zeichen.
  Abgleichwörter gelten auch mit ae/oe/ue/ss und ohne Zeichen am Buchstaben (Çelik → celik, Łukasz → lukasz). Ab fünf
  Zeichen genügt es, wenn die klein geschriebene Kennung ohne Trennzeichen das Wort enthält (`btnmustermann`,
  `btnMcDonald`; SEC A1). Dazu zählt der eigene Name des Elements, wenn er nicht
  ausgegeben wird; bei Feldern, Listen und Sonstigem nicht, wenn er nur dem freien Text davor gleicht
  (`testdata/filter`). Wörter, die in der Tabelle stehen (Kennung, Beschriftung, Fenster), sind kein Treffer.
- **Hinweisfenster:** Nur Knöpfe behalten Text und Kennung; auch diese Kennung läuft durch die Ausgabestufe.
- **Gesuchte Art im Dokument- oder Webbereich:** Liegt dort ein Element der Art des gesuchten Eintrags, bleibt `elemente`
  leer; `eintrag` und `fenster` bleiben gesetzt. Die Suche sieht solche Elemente, die Ausgabe nie; sonst sähe der Kern
  ein scheinbar vollständiges Fenster nur mit falschen Elementen (SEC P2).
- Mehr als 300 Elemente, 32 KiB oder ein unvollständiger Baum: `elemente` leer. `elemente` ist immer eine Liste;
  `eintrag` und `fenster` sind nur zusammen leer.

## Spiegel der Kern-Regeln

`testdata/` ist bytegleich aus dem Kern (Herkunft in `testdata/README.md`, `SHA256SUMS`). Der Stand war beim Spiegeln
noch nicht gemergt; ändert der Kern ihn, den Spiegel nachziehen. Die Adressregel hier ist strenger als die des Kerns
(jedes `@`, Pfade mit `\`).

## Restlücken und Nicht-Heilbares

- Steht ein Personenname in der **eigenen** Beschriftung eines Knopfs und sonst nur als freier Text oder als
  Gruppenname im Fenster, kann er im Aufbau stehen: Beides gehört bewusst nicht zum Abgleich. Der Abgleich trifft
  außerdem nur ganze Wörter ab drei Zeichen. In Kennungen bleiben Namen mit drei oder vier Zeichen ohne Wortgrenze
  (`btnotto`) und andere Umschriften als die genannten (`Jørgen` als `joergen`) unerkannt.
- Ein nicht ausgegebener Text macht auch eine harmlose Kennung `[variabel]`, wenn beide ein Wort teilen („Akte Müller
  öffnen“ und `btnAkte`). Das ist gewollt: Der Läufer kann Fachwort und Name nicht unterscheiden. Wer das Element
  heilbar halten will, nennt es in `oberflaeche.json`.
- Die Ausgabestufe der Kennung gilt nicht für `klasse`: Sie geht nur durch die Formprüfung hinaus.
- **WinForms** vergibt Klassennamen je Start neu (`WindowsForms10.BUTTON.app.0.…`): Dort `klasse` in
  `oberflaeche.json` leer lassen. Die Kennung ist dort der Steuerelementname.
- Nicht heilbar: Elemente ohne eigene Beschriftung und ohne feste Kennung, Inhalte von Listen und Tabellen, Elemente
  in Dokument- und Webbereichen, Fenster über 5.000 Knoten, Elemente, die nur UI-los gezeichnet sind.

## Prüfen

`go test ./internal/oberflaeche/` (auch `-fuzz=FuzzTabelleLesen`), `python3 probe/oberflaeche_mutations.py` aus
`desktop-runner/`. Die nativen Proben gegen echte Fenster liegen in `internal/platform/uia_windows_test.go`.

//! Ablauf des Wächters: auf den job warten, das Skript starten, drei Pumpen,
//! Ende melden. `kill(-1)` fällt im Lauf erst nach dem Ende des Skripts, damit
//! die Ausgabe sicher zu Ende geht (#2334); Ernten bleibt dem Abschluss (`ende`).

use crate::base64;
use crate::draht::{
    Datei, Exited, Hello, Job, Log, LogEin, Output, SkriptFehler, TYP_ERROR, TYP_ETL_CHUNK,
    TYP_ETL_END, TYP_ETL_NEXT, TYP_ETL_OPEN, TYP_JOB, TYP_LOG, TYP_OUTPUT, TYP_TOOL_CALL,
    TYP_TOOL_RESULT, typ_von,
};
use crate::ende::EndeOps;
use crate::logpuffer::LogPuffer;
use crate::rahmen::{MAX_JOB_RAHMEN, lies_rahmen, schreibe_rahmen};
use crate::system;
use crate::utf8;
use crate::vorgaben::{Konfig, gueltiger_pin_pfad, kind_umgebung, libs_argument, python_argumente};
use std::fs::{DirBuilder, OpenOptions};
use std::io::{self, Read, Write};
use std::net::Shutdown;
use std::os::fd::AsRawFd;
use std::os::unix::fs::{DirBuilderExt, OpenOptionsExt};
use std::os::unix::net::UnixStream;
use std::os::unix::process::ExitStatusExt;
use std::path::{Path, PathBuf};
use std::process::{Command, ExitStatus, Stdio};
use std::sync::mpsc::{self, Receiver};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::{Duration, Instant};

/// Obergrenze, in der nach dem Ende des Skripts alles beim vermittler sein muss
/// (#2334, wie `AusgabeFrist` im Go-Wächter): Offen ist höchstens eine Pipe voll,
/// wie schnell sie abfließt, bestimmt allein der vermittler.
const AUSGABE_FRIST: Duration = Duration::from_secs(10);
/// Obergrenze fürs Ernten nach `kill(-1)`.
const ERNTE_FRIST: Duration = Duration::from_secs(2);
/// Stapelgröße der Hilfsfäden: Die Puffer liegen auf dem Heap.
const STAPEL: usize = 512 << 10;

/// Baut das `exited` aus dem Prozessstatus des direkten Kindes und der
/// Fehlermeldung des Bootstraps: Exit-Code oder, bei einem Signal, Code -1
/// samt Signalnummer.
pub fn exited_aus_status(status: ExitStatus, fehler: Option<&SkriptFehler>) -> Exited {
    let mut exited = Exited::mit_code(-1);
    if let Some(signal) = status.signal() {
        exited.signal = signal;
    } else if let Some(code) = status.code() {
        exited.code = code;
    }
    if let Some(f) = fehler {
        exited.error_type = f.error_type.clone();
        exited.error_at = f.error_at.clone();
    }
    exited
}

/// Verbindet sich, meldet `hello` und wartet auf den `job`. Ein ungültiger oder
/// abgeschnittener Rahmen schließt die Verbindung; nach `pause` folgt eine neue,
/// mit derselben Instanz: In dieser Instanz lief noch kein Skript.
pub fn warte_auf_job(socket: &Path, hello: &Hello, pause: Duration) -> (UnixStream, Job) {
    // Eine Fehlerlage gibt es nicht: Hello besteht aus Zeichenketten und Zahlen.
    let hello_rahmen = serde_json::to_vec(hello).unwrap_or_default();
    loop {
        if let Ok(mut verbindung) = UnixStream::connect(socket)
            && let Some(job) = hello_senden_und_job_lesen(&mut verbindung, &hello_rahmen)
        {
            return (verbindung, job);
        }
        std::thread::sleep(pause);
    }
}

fn hello_senden_und_job_lesen(verbindung: &mut UnixStream, hello: &[u8]) -> Option<Job> {
    schreibe_rahmen(verbindung, hello).ok()?;
    let nutzlast = lies_rahmen(verbindung, MAX_JOB_RAHMEN).ok()?;
    let job: Job = serde_json::from_slice(&nutzlast).ok()?;
    (job.r#type == TYP_JOB).then_some(job)
}

/// Legt die Dateien des Pins unter `wurzel` ab. Nur gültige relative Pfade;
/// Dateien 0600, Ordner 0700, nie ausführbar.
fn schreibe_dateien(wurzel: &Path, dateien: &[Datei]) -> io::Result<()> {
    for datei in dateien {
        if !gueltiger_pin_pfad(&datei.path) {
            return Err(io::Error::other("unzulässiger Dateipfad im job"));
        }
        let daten = base64::dekodiere(&datei.data_b64)
            .ok_or_else(|| io::Error::other("Datei nicht lesbar"))?;
        let ziel = wurzel.join(&datei.path);
        if let Some(ordner) = ziel.parent() {
            DirBuilder::new()
                .recursive(true)
                .mode(0o700)
                .create(ordner)?;
        }
        let mut f = OpenOptions::new()
            .write(true)
            .create(true)
            .truncate(true)
            .mode(0o600)
            .open(&ziel)?;
        f.write_all(&daten)?;
    }
    Ok(())
}

fn sperre<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(PoisonError::into_inner)
}

/// Was die Pumpen gemeinsam nutzen: die Schreibseite zum vermittler (ein
/// Rahmen nach dem anderen) und die letzte Fehlermeldung des Bootstraps.
struct Gemeinsam {
    schreiber: Mutex<UnixStream>,
    fehler: Mutex<Option<SkriptFehler>>,
}

impl Gemeinsam {
    fn senden(&self, nutzlast: &[u8]) -> io::Result<()> {
        schreibe_rahmen(&mut *sperre(&self.schreiber), nutzlast)
    }

    fn senden_json<T: serde::Serialize>(&self, wert: &T) -> io::Result<()> {
        let nutzlast = serde_json::to_vec(wert).map_err(io::Error::other)?;
        self.senden(&nutzlast)
    }
}

enum Ereignis {
    KindEnde(io::Result<ExitStatus>),
    VerbindungEnde,
}

fn starte<F: FnOnce() + Send + 'static>(f: F) -> bool {
    std::thread::Builder::new()
        .stack_size(STAPEL)
        .spawn(f)
        .is_ok()
}

/// stdout in Abschnitten; ein angebrochenes UTF-8-Zeichen wandert in den nächsten.
/// `true`: bis zum Ende gelesen und alles gesendet.
fn pumpe_ausgabe<R: Read>(gemeinsam: &Gemeinsam, mut stdout: R) -> bool {
    let mut puffer = vec![0u8; 64 << 10];
    let mut rest: Vec<u8> = Vec::new();
    loop {
        match stdout.read(&mut puffer) {
            Ok(n) if n > 0 => {
                rest.extend_from_slice(&puffer[..n]);
                let schnitt = utf8::unvollstaendiger_schwanz(&rest);
                if schnitt > 0 {
                    let text = utf8::repariere(&rest[..schnitt]);
                    let rahmen = Output {
                        r#type: TYP_OUTPUT,
                        data: &text,
                    };
                    if gemeinsam.senden_json(&rahmen).is_err() {
                        return false;
                    }
                    rest.drain(..schnitt);
                }
            }
            Err(e) if e.kind() == io::ErrorKind::Interrupted => {}
            ende => {
                let mut gesendet = true;
                if !rest.is_empty() {
                    let text = utf8::repariere(&rest);
                    let rahmen = Output {
                        r#type: TYP_OUTPUT,
                        data: &text,
                    };
                    gesendet = gemeinsam.senden_json(&rahmen).is_ok();
                }
                return gesendet && ende.is_ok();
            }
        }
    }
}

// Rust hat keine Objektquelle. Die Antwort entsteht lokal und enthält
// ausschließlich die positive ID und feste Felder.
fn objekt_absagen(ziel: &Mutex<UnixStream>, p: &[u8]) -> io::Result<()> {
    #[derive(serde::Deserialize)]
    #[serde(deny_unknown_fields)]
    struct Oeffnen {
        #[serde(rename = "type")]
        typ: String,
        id: i64,
        ablage: String,
        schluessel: String,
        richtung: String,
    }
    let o: Oeffnen = serde_json::from_slice(p).map_err(io::Error::other)?;
    if o.typ != "objekt_open"
        || o.id <= 0
        || o.ablage.is_empty()
        || o.schluessel.is_empty()
        || o.richtung != "lesen"
    {
        return Err(io::ErrorKind::InvalidData.into());
    }
    let antwort = format!(
        r#"{{"type":"objekt_end","id":{},"status":"nicht_verfuegbar","bytes":0,"sha256":""}}"#,
        o.id
    );
    schreibe_rahmen(&mut *sperre(ziel), antwort.as_bytes())
}

/// Reicht `tool_call` und die ETL-Rahmen `etl_open`/`etl_next` unverändert durch,
/// begrenzt den Lauf-Log und merkt sich die Fehlermeldung. Der ausdrückliche Log
/// ist der einzige zusätzliche Textkanal (M6).
fn pumpe_bootstrap<R: Read>(
    gemeinsam: &Gemeinsam,
    mut kanal: R,
    ziel: &Mutex<UnixStream>,
    ende: &mpsc::Sender<Ereignis>,
) -> bool {
    // `false`: Gelesenes ließ sich nicht weitergeben.
    let mut log = LogPuffer::neu();
    while let Ok(nutzlast) = lies_rahmen(&mut kanal, MAX_JOB_RAHMEN) {
        // Gelesen wird wie in Go (U+FFFD statt Abweisung); durchgereicht wird roh.
        let lesbar = utf8::json_wie_go(&nutzlast);
        let Ok(typ) = typ_von(&lesbar) else {
            continue;
        };
        match typ.as_str() {
            TYP_LOG => {
                if log.gekuerzt() {
                    continue;
                }
                if let Ok(nachricht) = serde_json::from_slice::<LogEin>(&lesbar) {
                    // Kürzen und Text prüfen VOR dem Weiterreichen (SEC B2).
                    let daten = log.anhaengen(&nachricht.data);
                    if !daten.is_empty() {
                        let rahmen = Log {
                            r#type: TYP_LOG,
                            data: &daten,
                        };
                        if gemeinsam.senden_json(&rahmen).is_err() {
                            return false;
                        }
                    }
                }
            }
            TYP_TOOL_CALL | TYP_ETL_OPEN | TYP_ETL_NEXT => {
                // Der Wächter liest den Strom nicht und kennt nur die Richtung.
                if gemeinsam.senden(&nutzlast).is_err() {
                    return false;
                }
            }
            "objekt_open" if objekt_absagen(ziel, &nutzlast).is_ok() => {}
            t if t.starts_with("objekt_") => {
                // Leerrahmen löst beim Vermittler limit/frame aus.
                let _ = gemeinsam.senden(&[]);
                let _ = ende.send(Ereignis::VerbindungEnde);
                return false;
            }
            TYP_ERROR => {
                if let Ok(fehler) = serde_json::from_slice::<SkriptFehler>(&lesbar) {
                    *sperre(&gemeinsam.fehler) = Some(fehler);
                }
            }
            _ => {}
        }
    }
    true
}

/// Reicht `tool_result` und `etl_chunk`/`etl_end` an den Bootstrap durch. Endet die
/// Verbindung, ist der Lauf vorbei (Wandzeit, Grenze, V1).
fn pumpe_vermittler<R: Read>(mut quelle: R, ziel: &Mutex<UnixStream>, gemeinsam: &Gemeinsam) {
    while let Ok(nutzlast) = lies_rahmen(&mut quelle, MAX_JOB_RAHMEN) {
        let Ok(typ) = typ_von(&nutzlast) else {
            continue;
        };
        if typ.starts_with("objekt_") {
            let _ = gemeinsam.senden(&[]);
            return;
        }
        if matches!(typ.as_str(), TYP_TOOL_RESULT | TYP_ETL_CHUNK | TYP_ETL_END)
            && schreibe_rahmen(&mut *sperre(ziel), &nutzlast).is_err()
        {
            return;
        }
    }
}

/// Zustand nach dem Lauf; setzt die Schritte des Abschlusses um (`ende::beende`).
pub struct Abschluss {
    gemeinsam: Arc<Gemeinsam>,
    steuer: Option<UnixStream>,
    abgebrochen: bool,
    exited: Option<Exited>,
    proc_ordner: PathBuf,
}

impl Abschluss {
    fn fehlgeschlagen(gemeinsam: Arc<Gemeinsam>, steuer: Option<UnixStream>) -> Self {
        Abschluss {
            gemeinsam,
            steuer,
            abgebrochen: false,
            exited: Some(Exited::mit_code(1)),
            proc_ordner: PathBuf::from("/proc"),
        }
    }
}

/// Gibt es in `proc_ordner` außer PID 1 und dem eigenen Prozess noch einen Prozess?
/// Nicht lesbar zählt als ja.
pub fn andere_prozesse(proc_ordner: &Path, eigene_pid: u32) -> bool {
    let Ok(eintraege) = std::fs::read_dir(proc_ordner) else {
        return true;
    };
    let eigene = eigene_pid.to_string();
    for eintrag in eintraege {
        let Ok(eintrag) = eintrag else {
            return true;
        };
        let name = eintrag.file_name();
        let Some(name) = name.to_str() else {
            continue;
        };
        if name.parse::<u64>().is_err() || name == "1" || name == eigene {
            continue;
        }
        return true;
    }
    false
}

impl EndeOps for Abschluss {
    fn sende_exited(&mut self) {
        if self.abgebrochen {
            return;
        }
        if let Some(exited) = &self.exited {
            let _ = self.gemeinsam.senden_json(exited);
        }
    }

    fn kill_alle(&mut self) {
        system::kill_alle();
    }

    fn ernte_alle(&mut self) {
        let frist = Instant::now() + ERNTE_FRIST;
        while Instant::now() < frist {
            match system::ernte_ein_kind() {
                system::Ernte::KeineKinder => return,
                system::Ernte::Geerntet => {}
                system::Ernte::NichtsBereit => std::thread::sleep(Duration::from_millis(10)),
            }
        }
    }

    fn andere_leben(&mut self) -> bool {
        andere_prozesse(&self.proc_ordner, std::process::id())
    }

    fn schliesse(&mut self) {
        match &self.steuer {
            Some(steuer) => {
                let _ = steuer.shutdown(Shutdown::Both);
            }
            None => {
                let _ = sperre(&self.gemeinsam.schreiber).shutdown(Shutdown::Both);
            }
        }
    }

    fn schlafe_bis(&mut self, zeitpunkt: Instant) {
        std::thread::sleep(zeitpunkt.saturating_duration_since(Instant::now()));
    }
}

/// Führt den einen Lauf aus und liefert den Abschluss. Jeder Fehler vor oder
/// beim Start ergibt `exited` mit Code 1.
pub fn fuehre_aus(konf: &Konfig, verbindung: UnixStream, job: Job) -> Abschluss {
    let steuer = verbindung.try_clone().ok();
    let lesekopie = verbindung.try_clone().ok();
    let gemeinsam = Arc::new(Gemeinsam {
        schreiber: Mutex::new(verbindung),
        fehler: Mutex::new(None),
    });
    let Some(lesekopie) = lesekopie else {
        return Abschluss::fehlgeschlagen(gemeinsam, steuer);
    };
    match starte_lauf(konf, &gemeinsam, lesekopie, job) {
        Some((abgebrochen, exited)) => Abschluss {
            gemeinsam,
            steuer,
            abgebrochen,
            exited,
            proc_ordner: PathBuf::from("/proc"),
        },
        None => Abschluss::fehlgeschlagen(gemeinsam, steuer),
    }
}

/// `None`: der Lauf kam nicht zustande (Code 1). Sonst `(abgebrochen, exited)`.
fn starte_lauf(
    konf: &Konfig,
    gemeinsam: &Arc<Gemeinsam>,
    vom_vermittler: UnixStream,
    job: Job,
) -> Option<(bool, Option<Exited>)> {
    let pin_ordner = konf.arbeitsordner.join("pin");
    // Zuerst prüfen: ein ungültiges libs startet nichts.
    let libs = libs_argument(&job.libs).ok()?;
    let argumente = python_argumente(konf, &pin_ordner.display().to_string(), &job.entry, libs);
    schreibe_dateien(&pin_ordner, &job.files).ok()?;
    let (unsere, ihre) = UnixStream::pair().ok()?;
    let eingabe: Vec<u8> = job
        .input
        .as_ref()
        .map_or_else(|| b"{}".to_vec(), |roh| roh.get().as_bytes().to_vec());

    // stderr bleibt /dev/null: automatische Tracebacks bleiben drinnen (M6).
    let mut befehl = Command::new(&konf.python);
    befehl
        .args(&argumente)
        .current_dir(&pin_ordner)
        .env_clear()
        .envs(kind_umgebung())
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::null());
    system::kind_befehl_vorbereiten(&mut befehl, ihre.as_raw_fd());
    // Erst starten, dann Fäden: fork läuft so in einem Prozess mit einem Faden.
    let mut kind = befehl.spawn().ok()?;
    drop(ihre);
    drop(befehl);

    let stdin = kind.stdin.take();
    let stdout = kind.stdout.take();
    let (ereignis_tx, ereignis_rx) = mpsc::channel::<Ereignis>();
    // Jeder Leser meldet, ob er seinen Strom bis zum Ende weitergegeben hat.
    let (aus_fertig_tx, aus_fertig) = mpsc::channel::<bool>();
    let (boot_fertig_tx, boot_fertig) = mpsc::channel::<bool>();

    let bootstrap_lesen = unsere.try_clone().ok();
    let bootstrap_schreiben = unsere.try_clone().ok();
    let (Some(stdin), Some(stdout), Some(bootstrap_lesen), Some(bootstrap_schreiben)) =
        (stdin, stdout, bootstrap_lesen, bootstrap_schreiben)
    else {
        return None;
    };

    // Lokale Antworten und Antworten des Vermittlers dürfen sich auch
    // bei Teil-Schreibvorgängen nicht verschachteln.
    let ziel = Arc::new(Mutex::new(bootstrap_schreiben));
    let ok = starte(move || {
        let mut stdin = stdin;
        let _ = stdin.write_all(&eingabe);
    }) && starte({
        let gemeinsam = Arc::clone(gemeinsam);
        move || {
            let _ = aus_fertig_tx.send(pumpe_ausgabe(&gemeinsam, stdout));
        }
    }) && starte({
        let gemeinsam = Arc::clone(gemeinsam);
        let ziel = Arc::clone(&ziel);
        let ende = ereignis_tx.clone();
        move || {
            let ganz = pumpe_bootstrap(&gemeinsam, bootstrap_lesen, &ziel, &ende);
            let _ = boot_fertig_tx.send(ganz);
        }
    }) && starte({
        let ereignis_tx = ereignis_tx.clone();
        let gemeinsam = Arc::clone(gemeinsam);
        move || {
            pumpe_vermittler(vom_vermittler, &ziel, &gemeinsam);
            let _ = ereignis_tx.send(Ereignis::VerbindungEnde);
        }
    }) && starte(move || {
        let _ = ereignis_tx.send(Ereignis::KindEnde(kind.wait()));
    });
    if !ok {
        let _ = unsere.shutdown(Shutdown::Both);
        return None;
    }

    let ergebnis = match ereignis_rx.recv() {
        Ok(Ereignis::KindEnde(status)) => {
            // Erst alle übrigen Prozesse des Laufs: Damit ist jedes Schreibende
            // zu. kill(-1) nur als Init; die Tests laufen in-process.
            if std::process::id() == 1 {
                system::kill_alle();
            }
            if ausgabe_vollstaendig([&aus_fertig, &boot_fertig]) {
                let fehler = sperre(&gemeinsam.fehler).clone();
                let exited = match status {
                    Ok(status) => exited_aus_status(status, fehler.as_ref()),
                    Err(_) => Exited::mit_code(-1),
                };
                Some((false, Some(exited)))
            } else {
                // Ohne exited meldet der vermittler limit/sandbox_lost, nie ok.
                eprintln!("guard: Ausgabe unvollständig");
                Some((true, None))
            }
        }
        Ok(Ereignis::VerbindungEnde) | Err(_) => Some((true, None)),
    };
    let _ = unsere.shutdown(Shutdown::Both);
    ergebnis
}

/// Wartet, bis beide Leser ihren Strom bis zum Ende gesendet haben, zusammen
/// höchstens `AUSGABE_FRIST`.
fn ausgabe_vollstaendig(leser: [&Receiver<bool>; 2]) -> bool {
    let frist = Instant::now() + AUSGABE_FRIST;
    leser
        .iter()
        .all(|l| l.recv_timeout(frist.saturating_duration_since(Instant::now())) == Ok(true))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::draht::TYP_HELLO;
    use crate::rahmen::{MAX_JOB_RAHMEN, lies_rahmen, schreibe_rahmen};
    use std::os::unix::net::UnixListener;
    use std::os::unix::process::ExitStatusExt;

    // Echter Bootstrap über fd 3. Der Vermittler beantwortet nichts.
    fn objekt_lauf(name: &str, skript: &str, eingang: Option<&[u8]>) {
        let dir = std::env::temp_dir().join(format!("jnpt-objekt-{}-{name}", std::process::id()));
        let pin = dir.join("pin");
        std::fs::create_dir_all(&pin).unwrap();
        std::fs::write(pin.join("main.py"), skript).unwrap();
        let konf = Konfig {
            arbeitsordner: dir.clone(),
            python: "python3".into(),
            bootstrap: std::fs::canonicalize("../sandbox/bootstrap.py").unwrap(),
            ..Konfig::standard()
        };
        let job = serde_json::from_str(r#"{"type":"job","entry":"main.py"}"#).unwrap();
        let (w, mut v) = UnixStream::pair().unwrap();
        v.set_read_timeout(Some(Duration::from_secs(2))).unwrap();
        let lauf = std::thread::spawn(move || {
            let mut a = fuehre_aus(&konf, w, job);
            a.sende_exited();
            a.abgebrochen
        });
        if let Some(p) = eingang {
            schreibe_rahmen(&mut v, p).unwrap();
        }
        let antwort = lies_rahmen(&mut v, MAX_JOB_RAHMEN);
        let _ = v.shutdown(Shutdown::Both);
        let abbruch = lauf.join().unwrap();
        std::fs::remove_file(pin.join("main.py")).unwrap();
        std::fs::remove_dir(pin).unwrap();
        std::fs::remove_dir(dir).unwrap();
        if name == "open" {
            assert_eq!(antwort.unwrap(), br#"{"type":"exited","code":0}"#);
            assert!(!abbruch);
        } else {
            assert!(
                matches!(antwort, Err(crate::rahmen::RahmenFehler::Leer)),
                "{name}: {antwort:?}"
            );
            assert!(abbruch);
        }
    }

    #[test]
    fn objekt_open_antwortet_sofort() {
        objekt_lauf(
            "open",
            r#"import januaport, os
januaport.objekt_lesen.__globals__["_WORK"] = os.path.dirname(os.getcwd())
for i in range(2):
    try:
        januaport.objekt_lesen("box", "a/b", "ziel")
    except januaport.ObjektFehler as e:
        assert e.status == "nicht_verfuegbar"
    else:
        raise AssertionError
"#,
            None,
        );
    }

    #[test]
    fn objekt_falsche_richtung_vom_vermittler() {
        objekt_lauf(
            "vom_vermittler",
            "import januaport\njanuaport.call.__globals__['_recv']()",
            Some(br#"{"type":"objekt_end","id":1}"#),
        );
    }

    #[test]
    fn objekt_sonst_rahmenfehler() {
        for typ in [
            "objekt_next",
            "objekt_close",
            "objekt_bereit",
            "objekt_chunk",
            "objekt_end",
            "objekt_fremd",
            "objekt_open",
        ] {
            let skript = format!(
                "import januaport\ng=januaport.call.__globals__\ng['_send'](dict(type='{typ}',id=1))\ng['_recv']()"
            );
            objekt_lauf(typ, &skript, None);
        }
    }

    #[test]
    fn objekt_open_ungueltig() {
        for (name, feld) in [
            ("id", "id=0"),
            ("richtung", "richtung='schreiben'"),
            ("ablage", "ablage=''"),
            ("schluessel", "schluessel=''"),
            ("zusatz", "extra=True"),
        ] {
            let skript = format!(
                "import januaport\ng=januaport.call.__globals__\nm=dict(type='objekt_open',id=1,ablage='box',schluessel='a',richtung='lesen')\nm.update({feld})\ng['_send'](m)\ng['_recv']()"
            );
            objekt_lauf(name, &skript, None);
        }
    }

    fn hello() -> Hello {
        Hello {
            r#type: TYP_HELLO,
            instance: "0123456789abcdef0123456789abcdef".into(),
            isolation: "standard",
            seccomp: 2,
            profile: "jnpt",
        }
    }

    #[test]
    fn andere_prozesse_zaehlt_nur_fremde_nummern() {
        let dir = std::env::temp_dir().join(format!("jnpt-waechter-proc-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        std::fs::create_dir_all(&dir).unwrap();
        for name in ["1", "42", "self", "cpuinfo", "7x"] {
            std::fs::create_dir_all(dir.join(name)).unwrap();
        }
        // 42 ist die eigene PID, 1 gehört dem Wächter: übrig bleiben nur Nichtnummern.
        assert!(!andere_prozesse(&dir, 42));
        assert!(andere_prozesse(&dir, 43));
        assert!(andere_prozesse(&dir.join("fehlt"), 1));
        let _ = std::fs::remove_dir_all(&dir);
    }

    #[test]
    fn schreibe_dateien_setzt_modi_und_lehnt_schlechtes_ab() {
        use std::os::unix::fs::PermissionsExt;
        let dir = std::env::temp_dir().join(format!("jnpt-waechter-pin-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        let datei = |p: &str, d: &str| Datei {
            path: p.into(),
            data_b64: d.into(),
        };
        schreibe_dateien(&dir, &[datei("a/b/main.py", "aGk="), datei("x.py", "")]).unwrap();
        assert_eq!(std::fs::read(dir.join("a/b/main.py")).unwrap(), b"hi");
        let modus = |p: &Path| std::fs::metadata(p).unwrap().permissions().mode() & 0o777;
        assert_eq!(modus(&dir.join("a/b/main.py")), 0o600);
        assert_eq!(modus(&dir.join("a/b")), 0o700);
        for schlecht in [datei("../x", ""), datei(".git/c", ""), datei("y", "***")] {
            assert!(schreibe_dateien(&dir, &[schlecht]).is_err());
        }
        let _ = std::fs::remove_dir_all(&dir);
    }

    #[test]
    fn exited_aus_exit_code() {
        for code in [0, 1, 3, 255] {
            let e = exited_aus_status(ExitStatus::from_raw(code << 8), None);
            assert_eq!(e, Exited::mit_code(code));
        }
    }

    #[test]
    fn exited_aus_signal_hat_code_minus_eins() {
        for sig in [9, 11, 15] {
            let e = exited_aus_status(ExitStatus::from_raw(sig), None);
            assert_eq!((e.code, e.signal), (-1, sig));
        }
    }

    #[test]
    fn exited_traegt_die_fehlermeldung_des_bootstraps() {
        let f = SkriptFehler {
            error_type: "ValueError".into(),
            error_at: "p/main.py:3".into(),
        };
        let e = exited_aus_status(ExitStatus::from_raw(1 << 8), Some(&f));
        assert_eq!(
            (e.code, e.error_type.as_str(), e.error_at.as_str()),
            (1, "ValueError", "p/main.py:3")
        );
    }

    #[test]
    fn ungueltiger_job_schliesst_und_meldet_dieselbe_instanz_erneut() {
        let dir = std::env::temp_dir().join(format!("jnpt-waechter-test-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let sock = dir.join("sandbox.sock");
        let _ = std::fs::remove_file(&sock);
        let ln = UnixListener::bind(&sock).unwrap();
        let server = std::thread::spawn(move || {
            let mut instanzen = Vec::new();
            // Verbindung 1 bis 4: kein JSON, Länge 0, falscher Typ, Überlänge; Verbindung 5: gültiger job.
            for i in 0..5 {
                let (mut c, _) = ln.accept().unwrap();
                let h = lies_rahmen(&mut c, MAX_JOB_RAHMEN).unwrap();
                instanzen.push(
                    serde_json::from_slice::<serde_json::Value>(&h).unwrap()["instance"]
                        .as_str()
                        .unwrap()
                        .to_string(),
                );
                match i {
                    0 => schreibe_rahmen(&mut c, b"nope!").unwrap(),
                    1 => std::io::Write::write_all(&mut c, &0u32.to_be_bytes()).unwrap(),
                    2 => schreibe_rahmen(&mut c, br#"{"type":"hello"}"#).unwrap(),
                    3 => std::io::Write::write_all(&mut c, &0xFFFF_FFFFu32.to_be_bytes()).unwrap(),
                    _ => {
                        schreibe_rahmen(&mut c, br#"{"type":"job","entry":"main.py","files":[]}"#)
                            .unwrap();
                        std::thread::sleep(Duration::from_millis(200));
                    }
                }
            }
            instanzen
        });
        let (_conn, job) = warte_auf_job(&sock, &hello(), Duration::from_millis(20));
        assert_eq!(job.entry, "main.py");
        let instanzen = server.join().unwrap();
        assert_eq!(instanzen.len(), 5);
        assert!(
            instanzen
                .iter()
                .all(|i| *i == "0123456789abcdef0123456789abcdef"),
            "{instanzen:?}"
        );
        let _ = std::fs::remove_dir_all(&dir);
    }

    #[test]
    fn ohne_socket_wird_wiederholt_bis_er_da_ist() {
        let dir = std::env::temp_dir().join(format!("jnpt-waechter-test2-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let sock = dir.join("sandbox.sock");
        let _ = std::fs::remove_file(&sock);
        let sock2 = sock.clone();
        let server = std::thread::spawn(move || {
            std::thread::sleep(Duration::from_millis(150));
            let ln = UnixListener::bind(&sock2).unwrap();
            let (mut c, _) = ln.accept().unwrap();
            lies_rahmen(&mut c, MAX_JOB_RAHMEN).unwrap();
            schreibe_rahmen(&mut c, br#"{"type":"job","entry":"x.py"}"#).unwrap();
            std::thread::sleep(Duration::from_millis(100));
        });
        let (_c, job) = warte_auf_job(&sock, &hello(), Duration::from_millis(20));
        assert_eq!(job.entry, "x.py");
        server.join().unwrap();
        let _ = std::fs::remove_dir_all(&dir);
    }
}

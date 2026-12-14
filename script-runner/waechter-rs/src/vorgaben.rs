//! Feste Vorgaben des Wächters: Orte, Umgebungstabelle, Argumenttabelle für
//! Python und die Prüfungen von Pin-Pfad und `libs` (Vertrag A.2, 4–6).

use std::path::PathBuf;

/// Mindestlebenszeit einer Instanz ab ihrem Start (B1).
pub const MIN_LEBENSZEIT_MS: u64 = 10_500;

/// Die festen Orte in der Sandbox.
#[derive(Clone, Debug)]
pub struct Konfig {
    pub socket: PathBuf,
    pub arbeitsordner: PathBuf,
    pub python: PathBuf,
    pub bootstrap: PathBuf,
}

impl Konfig {
    pub fn standard() -> Self {
        Konfig {
            socket: PathBuf::from("/run/script-runner/sandbox.sock"),
            arbeitsordner: PathBuf::from("/work"),
            python: PathBuf::from("/usr/local/bin/python3"),
            bootstrap: PathBuf::from("/usr/local/lib/script-runner/bootstrap.py"),
        }
    }
}

/// Die ganze Umgebung des Skripts, nichts vom Container oder vom Wächter.
pub fn kind_umgebung() -> [(&'static str, &'static str); 6] {
    [
        ("PATH", "/usr/local/bin:/usr/bin:/bin"),
        ("HOME", "/work"),
        ("TMPDIR", "/tmp"),
        ("LANG", "C.UTF-8"),
        ("OPENBLAS_NUM_THREADS", "1"),
        ("OMP_NUM_THREADS", "1"),
    ]
}

/// Relativ, ohne leere, `.`- oder `..`-Bestandteile, ohne `.git` in beliebiger
/// Schreibung, ohne Backslash und Steuerzeichen (`gitref.ValidPinPath`).
pub fn gueltiger_pin_pfad(pfad: &str) -> bool {
    if pfad.is_empty() || pfad.starts_with('-') || pfad.starts_with('/') {
        return false;
    }
    if pfad.chars().any(|c| c == '\\' || c.is_control()) {
        return false;
    }
    pfad.split('/').all(|teil| {
        !teil.is_empty() && teil != "." && teil != ".." && !teil.eq_ignore_ascii_case(".git")
    })
}

/// `libs` des jobs: leer heißt keine Bibliotheken, sonst genau 64 kleine Hexzeichen.
pub fn libs_argument(libs: &str) -> Result<Option<&str>, ()> {
    if libs.is_empty() {
        return Ok(None);
    }
    let gueltig = libs.len() == 64
        && libs
            .bytes()
            .all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b));
    if gueltig { Ok(Some(libs)) } else { Err(()) }
}

/// Argumente für Python: -I, Bootstrap, Pin-Ordner, Einstieg, optional der Lock-Hash.
pub fn python_argumente(
    konf: &Konfig,
    pin_ordner: &str,
    entry: &str,
    libs: Option<&str>,
) -> Vec<String> {
    let mut args = vec![
        "-I".to_string(),
        konf.bootstrap.display().to_string(),
        pin_ordner.to_string(),
        entry.to_string(),
    ];
    args.extend(libs.map(str::to_string));
    args
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn standardorte_wie_im_go_waechter() {
        let k = Konfig::standard();
        assert_eq!(k.socket, PathBuf::from("/run/script-runner/sandbox.sock"));
        assert_eq!(k.arbeitsordner, PathBuf::from("/work"));
        assert_eq!(k.python, PathBuf::from("/usr/local/bin/python3"));
        assert_eq!(
            k.bootstrap,
            PathBuf::from("/usr/local/lib/script-runner/bootstrap.py")
        );
        assert_eq!(MIN_LEBENSZEIT_MS, 10_500);
    }

    #[test]
    fn umgebung_entspricht_der_vertragstabelle() {
        assert_eq!(
            kind_umgebung(),
            [
                ("PATH", "/usr/local/bin:/usr/bin:/bin"),
                ("HOME", "/work"),
                ("TMPDIR", "/tmp"),
                ("LANG", "C.UTF-8"),
                ("OPENBLAS_NUM_THREADS", "1"),
                ("OMP_NUM_THREADS", "1"),
            ]
        );
    }

    #[test]
    fn pin_pfade() {
        for ok in [
            "main.py",
            "a/b.py",
            "ü/ä.py",
            "a.b/c",
            "a/.gitignore",
            "a/git",
        ] {
            assert!(gueltiger_pin_pfad(ok), "{ok:?} soll gelten");
        }
        for schlecht in [
            "", "-x", "/abs", "a//b", "a/", "./a", "../x", "a/../b", "a/.", "a/.git/x", ".git",
            "a/.GIT", ".Git/x", "a\\b", "a\x01b", "a\x7fb", "a\nb", "a/\tb",
        ] {
            assert!(
                !gueltiger_pin_pfad(schlecht),
                "{schlecht:?} darf nicht gelten"
            );
        }
    }

    #[test]
    fn libs_argument_nur_64_kleine_hexzeichen() {
        let h = "0123456789abcdef".repeat(4);
        assert_eq!(libs_argument(""), Ok(None));
        assert_eq!(libs_argument(&h), Ok(Some(h.as_str())));
        for schlecht in [
            &h[..63],
            &format!("{h}0"),
            &h.to_uppercase(),
            &format!("{}g", &h[..63]),
            &format!("{h}\n"),
            " ",
            "../../etc",
        ] {
            assert_eq!(libs_argument(schlecht), Err(()), "{schlecht:?}");
        }
    }

    #[test]
    fn python_argumente_mit_und_ohne_libs() {
        let k = Konfig::standard();
        assert_eq!(
            python_argumente(&k, "/work/pin", "main.py", None),
            [
                "-I",
                "/usr/local/lib/script-runner/bootstrap.py",
                "/work/pin",
                "main.py"
            ]
        );
        let h = "ab".repeat(32);
        assert_eq!(
            python_argumente(&k, "/work/pin", "sub/x.py", Some(&h)),
            vec![
                "-I".to_string(),
                k.bootstrap.display().to_string(),
                "/work/pin".into(),
                "sub/x.py".into(),
                h
            ]
        );
    }
}

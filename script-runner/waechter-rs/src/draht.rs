//! Rahmeninhalte auf dem Draht (Vertrag A.1), Gegenstück zu `internal/frame`.
//! Feldnamen und -reihenfolge entsprechen den Go-Strukturen; Felder mit
//! `omitempty` fehlen bei Nullwert.

use serde::{Deserialize, Deserializer, Serialize};
use serde_json::value::RawValue;

pub const TYP_HELLO: &str = "hello";
pub const TYP_JOB: &str = "job";
pub const TYP_TOOL_CALL: &str = "tool_call";
pub const TYP_TOOL_RESULT: &str = "tool_result";
pub const TYP_OUTPUT: &str = "output";
pub const TYP_LOG: &str = "log";
pub const TYP_EXITED: &str = "exited";
pub const TYP_ERROR: &str = "error";
pub const TYP_ETL_OPEN: &str = "etl_open";
pub const TYP_ETL_NEXT: &str = "etl_next";
pub const TYP_ETL_CHUNK: &str = "etl_chunk";
pub const TYP_ETL_END: &str = "etl_end";

/// Go behandelt `null` wie ein fehlendes Feld; so auch hier.
fn nullbar<'de, D, T>(d: D) -> Result<T, D::Error>
where
    D: Deserializer<'de>,
    T: Default + Deserialize<'de>,
{
    Ok(Option::<T>::deserialize(d)?.unwrap_or_default())
}

#[derive(Serialize, Debug)]
pub struct Hello {
    pub r#type: &'static str,
    pub instance: String,
    pub isolation: &'static str,
    pub seccomp: i64,
    pub profile: &'static str,
}

#[derive(Deserialize, Debug)]
pub struct Datei {
    #[serde(default, deserialize_with = "nullbar")]
    pub path: String,
    #[serde(default, deserialize_with = "nullbar")]
    pub data_b64: String,
}

#[derive(Deserialize, Debug)]
pub struct Job {
    #[serde(default, deserialize_with = "nullbar")]
    pub r#type: String,
    #[serde(default, deserialize_with = "nullbar")]
    pub files: Vec<Datei>,
    #[serde(default, deserialize_with = "nullbar")]
    pub entry: String,
    /// Die Rohbytes des Feldes `input`, unverändert an stdin des Skripts.
    #[serde(default)]
    pub input: Option<Box<RawValue>>,
    #[serde(default, deserialize_with = "nullbar")]
    pub libs: String,
}

#[derive(Serialize, Debug)]
pub struct Output<'a> {
    pub r#type: &'static str,
    pub data: &'a str,
}

#[derive(Serialize, Debug)]
pub struct Log<'a> {
    pub r#type: &'static str,
    pub data: &'a str,
}

/// Eingehender `log`-Rahmen des Bootstraps.
#[derive(Deserialize, Debug)]
pub struct LogEin {
    #[serde(default, deserialize_with = "nullbar")]
    pub data: String,
}

#[derive(Serialize, Debug, PartialEq, Eq, Clone)]
pub struct Exited {
    pub r#type: &'static str,
    pub code: i32,
    #[serde(skip_serializing_if = "is_zero")]
    pub signal: i32,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub error_type: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub error_at: String,
}

fn is_zero(n: &i32) -> bool {
    *n == 0
}

impl Exited {
    pub fn mit_code(code: i32) -> Self {
        Exited {
            r#type: TYP_EXITED,
            code,
            signal: 0,
            error_type: String::new(),
            error_at: String::new(),
        }
    }
}

/// Fehlermeldung des Bootstraps vor dem Ende einer Ausnahme.
#[derive(Deserialize, Debug, Clone)]
pub struct SkriptFehler {
    #[serde(default, deserialize_with = "nullbar")]
    pub error_type: String,
    #[serde(default, deserialize_with = "nullbar")]
    pub error_at: String,
}

#[derive(Debug, PartialEq, Eq)]
pub struct TypFehler;

/// Liest das Feld `type` eines Rahmens; fehlend, leer oder kein JSON ist ein Fehler.
pub fn typ_von(nutzlast: &[u8]) -> Result<String, TypFehler> {
    #[derive(Deserialize)]
    struct Kopf {
        r#type: Option<String>,
    }
    match serde_json::from_slice::<Kopf>(nutzlast) {
        Ok(Kopf { r#type: Some(t) }) if !t.is_empty() => Ok(t),
        _ => Err(TypFehler),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn typ_von_liest_das_feld() {
        assert_eq!(
            typ_von(br#"{"type":"tool_call","id":1}"#),
            Ok("tool_call".to_string())
        );
        assert_eq!(typ_von(br#"{"a":1,"type":"x"}"#), Ok("x".to_string()));
    }

    #[test]
    fn typ_von_lehnt_ab() {
        for p in [
            &br#"{"id":1}"#[..],
            br#"{"type":""}"#,
            br#"{"type":5}"#,
            b"nope!",
            b"",
            br#"[1]"#,
            br#"{"type":null}"#,
        ] {
            assert_eq!(
                typ_von(p),
                Err(TypFehler),
                "{:?}",
                String::from_utf8_lossy(p)
            );
        }
    }

    #[test]
    fn hello_hat_genau_diese_felder_in_dieser_reihenfolge() {
        let h = Hello {
            r#type: TYP_HELLO,
            instance: "ab".repeat(16),
            isolation: "standard",
            seccomp: 2,
            profile: "jnpt",
        };
        let want = format!(
            r#"{{"type":"hello","instance":"{}","isolation":"standard","seccomp":2,"profile":"jnpt"}}"#,
            "ab".repeat(16)
        );
        assert_eq!(serde_json::to_string(&h).unwrap(), want);
    }

    #[test]
    fn exited_laesst_nullwerte_weg() {
        assert_eq!(
            serde_json::to_string(&Exited::mit_code(0)).unwrap(),
            r#"{"type":"exited","code":0}"#
        );
        let mut e = Exited::mit_code(-1);
        e.signal = 9;
        assert_eq!(
            serde_json::to_string(&e).unwrap(),
            r#"{"type":"exited","code":-1,"signal":9}"#
        );
        let mut e = Exited::mit_code(1);
        e.error_type = "ValueError".into();
        e.error_at = "pin/main.py:3".into();
        assert_eq!(
            serde_json::to_string(&e).unwrap(),
            r#"{"type":"exited","code":1,"error_type":"ValueError","error_at":"pin/main.py:3"}"#
        );
    }

    #[test]
    fn output_und_log() {
        assert_eq!(
            serde_json::to_string(&Output {
                r#type: TYP_OUTPUT,
                data: "a\"\n"
            })
            .unwrap(),
            r#"{"type":"output","data":"a\"\n"}"#
        );
        assert_eq!(
            serde_json::to_string(&Log {
                r#type: TYP_LOG,
                data: "x"
            })
            .unwrap(),
            r#"{"type":"log","data":"x"}"#
        );
    }

    #[test]
    fn job_mit_allen_feldern_und_rohem_input() {
        let j: Job = serde_json::from_str(
            r#"{"type":"job","files":[{"path":"main.py","data_b64":"cHJpbnQ="}],"entry":"main.py","input":{"a": 1.0,  "b":12345678901234567890123},"libs":"ab"}"#,
        )
        .unwrap();
        assert_eq!(j.r#type, "job");
        assert_eq!(j.files.len(), 1);
        assert_eq!(j.files[0].path, "main.py");
        assert_eq!(j.files[0].data_b64, "cHJpbnQ=");
        assert_eq!(j.entry, "main.py");
        assert_eq!(j.libs, "ab");
        // Bytegleich, auch Leerraum und eine Zahl über u64: nichts wird neu formatiert.
        assert_eq!(
            j.input.as_ref().unwrap().get(),
            r#"{"a": 1.0,  "b":12345678901234567890123}"#
        );
    }

    #[test]
    fn job_fehlende_und_null_felder_sind_leer_wie_in_go() {
        let j: Job = serde_json::from_str(r#"{"type":"job"}"#).unwrap();
        assert!(j.files.is_empty() && j.entry.is_empty() && j.libs.is_empty() && j.input.is_none());
        let j: Job = serde_json::from_str(
            r#"{"type":"job","files":null,"entry":null,"libs":null,"input":null}"#,
        )
        .unwrap();
        assert!(j.files.is_empty() && j.entry.is_empty() && j.libs.is_empty());
        let j: Job =
            serde_json::from_str(r#"{"type":"job","files":[{"path":null}],"unbekannt":1}"#)
                .unwrap();
        assert_eq!(j.files[0].path, "");
    }

    #[test]
    fn job_mit_falschem_feldtyp_ist_ungueltig() {
        assert!(serde_json::from_str::<Job>(r#"{"type":"job","files":"x"}"#).is_err());
        assert!(serde_json::from_str::<Job>(r#"{"type":"job","entry":5}"#).is_err());
    }

    #[test]
    fn skriptfehler_und_log_ein() {
        let e: SkriptFehler = serde_json::from_str(
            r#"{"type":"error","error_type":"KeyError","error_at":"a/b.py:7"}"#,
        )
        .unwrap();
        assert_eq!(
            (e.error_type.as_str(), e.error_at.as_str()),
            ("KeyError", "a/b.py:7")
        );
        let e: SkriptFehler =
            serde_json::from_str(r#"{"type":"error","error_type":"KeyError"}"#).unwrap();
        assert_eq!(e.error_at, "");
        let l: LogEin = serde_json::from_str(r#"{"type":"log","data":"hi\n"}"#).unwrap();
        assert_eq!(l.data, "hi\n");
    }
}

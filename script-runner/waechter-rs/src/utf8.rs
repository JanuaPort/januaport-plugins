//! UTF-8-Regeln des Go-Wächters: Ausgabe in Stücken ohne angebrochenes Zeichen
//! (`incompleteTail`) und Reparatur ungültiger Bytes mit U+FFFD je Byte, wie es
//! `json.Marshal` bei einem Go-String tut.

/// Länge von `daten` ohne ein angebrochenes UTF-8-Zeichen am Ende.
pub fn unvollstaendiger_schwanz(daten: &[u8]) -> usize {
    let n = daten.len();
    for i in (n.saturating_sub(4)..n).rev() {
        if daten[i] & 0xC0 != 0x80 {
            return if ganzes_zeichen(&daten[i..]) { n } else { i };
        }
    }
    n
}

/// Wie Go `utf8.FullRune`: Ein ungültiger Anfang gilt als vollständig, weil er
/// als Zeichen der Breite 1 repariert wird.
fn ganzes_zeichen(p: &[u8]) -> bool {
    let Some(&erstes) = p.first() else {
        return false;
    };
    let (breite, lo, hi) = match erstes {
        0xC2..=0xDF => (2, 0x80, 0xBF),
        0xE0 => (3, 0xA0, 0xBF),
        0xE1..=0xEC | 0xEE..=0xEF => (3, 0x80, 0xBF),
        0xED => (3, 0x80, 0x9F),
        0xF0 => (4, 0x90, 0xBF),
        0xF1..=0xF3 => (4, 0x80, 0xBF),
        0xF4 => (4, 0x80, 0x8F),
        _ => return true,
    };
    if p.len() >= breite {
        return true;
    }
    // Zu kurz: unvollständig, außer ein vorhandenes Folgebyte ist schon ungültig.
    if p.len() > 1 && !(lo..=hi).contains(&p[1]) {
        return true;
    }
    p.len() > 2 && !(0x80..=0xBF).contains(&p[2])
}

/// Ersetzt jedes ungültige Byte durch U+FFFD (nicht je Folge, wie Go).
pub fn repariere(daten: &[u8]) -> String {
    let mut aus = String::with_capacity(daten.len());
    let mut rest = daten;
    while let Err(fehler) = std::str::from_utf8(rest) {
        let (gut, schlecht) = rest.split_at(fehler.valid_up_to());
        aus.push_str(&String::from_utf8_lossy(gut));
        aus.push('\u{fffd}');
        rest = &schlecht[1..];
    }
    aus.push_str(&String::from_utf8_lossy(rest));
    aus
}

/// Macht einen JSON-Rahmen des Bootstraps für serde lesbar, so wie Go ihn liest:
/// ungültige UTF-8-Bytes werden U+FFFD, ein einzelnes Surrogat-Escape
/// (`\udcff` aus Pythons `json.dumps` für `"\udcff"`) wird `\ufffd`; ein
/// gültiges Paar bleibt. serde_json weist beides sonst ab, und der Log-Rahmen
/// ginge verloren, wo der Go-Wächter U+FFFD weiterreicht (#1923, Sonde log_canary).
pub fn json_wie_go(nutzlast: &[u8]) -> std::borrow::Cow<'_, [u8]> {
    use std::borrow::Cow;
    let text: Cow<'_, [u8]> = match std::str::from_utf8(nutzlast) {
        Ok(_) => Cow::Borrowed(nutzlast),
        Err(_) => Cow::Owned(repariere(nutzlast).into_bytes()),
    };
    if !hat_einzelnes_surrogat(&text) {
        return text;
    }
    let b = &text[..];
    let mut aus = Vec::with_capacity(b.len());
    let mut i = 0;
    while i < b.len() {
        if b[i] != b'\\' || i + 1 >= b.len() {
            aus.push(b[i]);
            i += 1;
            continue;
        }
        match escape_u(b, i) {
            Some(0xD800..=0xDBFF) => match escape_u(b, i + 6) {
                Some(0xDC00..=0xDFFF) => {
                    aus.extend_from_slice(&b[i..i + 12]);
                    i += 12;
                }
                _ => {
                    aus.extend_from_slice(b"\\ufffd");
                    i += 6;
                }
            },
            Some(0xDC00..=0xDFFF) => {
                aus.extend_from_slice(b"\\ufffd");
                i += 6;
            }
            Some(_) => {
                aus.extend_from_slice(&b[i..i + 6]);
                i += 6;
            }
            None => {
                aus.extend_from_slice(&b[i..i + 2]);
                i += 2;
            }
        }
    }
    Cow::Owned(aus)
}

/// Wert eines `\uXXXX`-Escapes ab `i`, sonst `None`.
fn escape_u(b: &[u8], i: usize) -> Option<u32> {
    if i + 6 > b.len() || b[i] != b'\\' || b[i + 1] != b'u' {
        return None;
    }
    let hex = std::str::from_utf8(&b[i + 2..i + 6]).ok()?;
    if !hex.bytes().all(|c| c.is_ascii_hexdigit()) {
        return None;
    }
    u32::from_str_radix(hex, 16).ok()
}

/// Prüft ohne Kopie, ob ein einzelnes Surrogat-Escape vorkommt.
fn hat_einzelnes_surrogat(b: &[u8]) -> bool {
    let mut i = 0;
    while i < b.len() {
        if b[i] != b'\\' {
            i += 1;
            continue;
        }
        match escape_u(b, i) {
            Some(0xD800..=0xDBFF) => {
                if !matches!(escape_u(b, i + 6), Some(0xDC00..=0xDFFF)) {
                    return true;
                }
                i += 12;
            }
            Some(0xDC00..=0xDFFF) => return true,
            Some(_) => i += 6,
            None => i += 2,
        }
    }
    false
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn json_wie_go_surrogate_und_bytes() {
        let lies = |roh: &[u8]| -> String {
            let v: serde_json::Value = serde_json::from_slice(&json_wie_go(roh)).unwrap();
            v["data"].as_str().unwrap().to_string()
        };
        assert_eq!(lies(br#"{"data":"a\udcffb\n"}"#), "a\u{fffd}b\n");
        assert_eq!(lies(br#"{"data":"\ud800x"}"#), "\u{fffd}x");
        assert_eq!(lies(br#"{"data":"\ud800\u0041"}"#), "\u{fffd}A");
        assert_eq!(lies(br#"{"data":"\ud83d\ude00"}"#), "\u{1f600}");
        assert_eq!(lies(br#"{"data":"\\udcff"}"#), "\\udcff");
        assert_eq!(lies(b"{\"data\":\"a\xffb\"}"), "a\u{fffd}b");
        let sauber: &[u8] = br#"{"data":"ok"}"#;
        assert!(matches!(json_wie_go(sauber), std::borrow::Cow::Borrowed(_)));
    }

    #[test]
    fn schwanz_laesst_vollstaendiges_unberuehrt() {
        for d in [
            &b""[..],
            b"abc",
            "äö".as_bytes(),
            "a€".as_bytes(),
            "a😀".as_bytes(),
        ] {
            assert_eq!(unvollstaendiger_schwanz(d), d.len(), "{d:?}");
        }
    }

    #[test]
    fn schwanz_schneidet_angebrochene_zeichen_ab() {
        assert_eq!(unvollstaendiger_schwanz(b"a\xc3"), 1);
        assert_eq!(unvollstaendiger_schwanz(b"a\xe2\x82"), 1);
        assert_eq!(unvollstaendiger_schwanz(b"a\xe2"), 1);
        assert_eq!(unvollstaendiger_schwanz(b"a\xf0\x9f\x98"), 1);
        assert_eq!(unvollstaendiger_schwanz(b"a\xf0\x9f"), 1);
        assert_eq!(unvollstaendiger_schwanz(b"\xc3"), 0);
    }

    #[test]
    fn schwanz_haelt_ungueltiges_fuer_vollstaendig() {
        // Ein ungültiger Anfang wird als Zeichen der Breite 1 repariert, nie zurückgehalten.
        for d in [
            &b"a\xff"[..],
            b"a\xc0",
            b"a\xe0\x80",
            b"a\xed\xa0",
            b"a\xf4\x90",
            b"a\x80",
            b"a\xf5",
        ] {
            assert_eq!(unvollstaendiger_schwanz(d), d.len(), "{d:?}");
        }
    }

    #[test]
    fn repariere_je_byte() {
        assert_eq!(repariere(b"ok"), "ok");
        assert_eq!(repariere("äö€".as_bytes()), "äö€");
        assert_eq!(repariere(b"a\xffb"), "a\u{fffd}b");
        // Abgeschnittenes Dreibytezeichen: zwei Bytes, zwei Ersatzzeichen (Go), nicht eines.
        assert_eq!(repariere(b"\xe2\x82"), "\u{fffd}\u{fffd}");
        assert_eq!(repariere(b"\x80\x80"), "\u{fffd}\u{fffd}");
    }
}

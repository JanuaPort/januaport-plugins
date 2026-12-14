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

#[cfg(test)]
mod tests {
    use super::*;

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

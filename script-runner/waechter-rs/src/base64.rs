//! Standard-Base64 wie Go `base64.StdEncoding.DecodeString`: Alphabet A–Z a–z
//! 0–9 + /, Auffüllung mit = Pflicht, CR und LF werden übergangen, nicht
//! kanonische Restbits sind erlaubt. Eigene Umsetzung, damit der Wächter keine
//! weitere Abhängigkeit braucht.

pub fn dekodiere(eingabe: &str) -> Option<Vec<u8>> {
    let zeichen: Vec<u8> = eingabe
        .bytes()
        .filter(|&b| b != b'\r' && b != b'\n')
        .collect();
    if !zeichen.len().is_multiple_of(4) {
        return None;
    }
    let gruppen = zeichen.len() / 4;
    let mut aus = Vec::with_capacity(gruppen * 3);
    for (i, gruppe) in zeichen.chunks_exact(4).enumerate() {
        // Auffüllung gibt es nur am Ende der letzten Gruppe, höchstens zweimal.
        let fuellung = if i + 1 == gruppen {
            gruppe.iter().rev().take_while(|&&c| c == b'=').count()
        } else {
            0
        };
        if fuellung > 2 {
            return None;
        }
        let mut wert: u32 = 0;
        for &c in &gruppe[..4 - fuellung] {
            wert = wert << 6 | u32::from(sechs_bit(c)?);
        }
        wert <<= 6 * fuellung;
        aus.extend_from_slice(&wert.to_be_bytes()[1..4 - fuellung]);
    }
    Some(aus)
}

fn sechs_bit(c: u8) -> Option<u8> {
    match c {
        b'A'..=b'Z' => Some(c - b'A'),
        b'a'..=b'z' => Some(c - b'a' + 26),
        b'0'..=b'9' => Some(c - b'0' + 52),
        b'+' => Some(62),
        b'/' => Some(63),
        _ => None,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn gueltige_eingaben() {
        let f: &[(&str, &[u8])] = &[
            ("", b""),
            ("Zg==", b"f"),
            ("Zm8=", b"fo"),
            ("Zm9v", b"foo"),
            ("Zm9vYg==", b"foob"),
            ("Zm9vYmE=", b"fooba"),
            ("Zm9vYmFy", b"foobar"),
            ("+/+/", &[0xfb, 0xff, 0xbf]),
        ];
        for (ein, aus) in f {
            assert_eq!(dekodiere(ein).as_deref(), Some(*aus), "{ein:?}");
        }
    }

    #[test]
    fn zeilenumbrueche_werden_uebergangen() {
        assert_eq!(dekodiere("Zm9v\nYmFy\n").as_deref(), Some(&b"foobar"[..]));
        assert_eq!(dekodiere("Zm9v\r\nYg==\r\n").as_deref(), Some(&b"foob"[..]));
        assert_eq!(dekodiere("Zg==\n").as_deref(), Some(&b"f"[..]));
    }

    #[test]
    fn nicht_kanonische_restbits_sind_wie_in_go_erlaubt() {
        assert_eq!(dekodiere("Zm9vYh==").as_deref(), Some(&b"foob"[..]));
    }

    #[test]
    fn ungueltige_eingaben() {
        for ein in [
            "Zg",
            "Zg=",
            "Zm9",
            "Z",
            "Zm9vY",
            "Zm 9v",
            "Zm9v=",
            "====",
            "Zg==Zg==",
            "Zg==x",
            "Zg=x",
            "Z===",
            "-_-_",
            "Zm9v\u{e4}",
            "=Zg=",
            "Zg\n=\n=x",
        ] {
            assert_eq!(dekodiere(ein), None, "{ein:?}");
        }
    }
}

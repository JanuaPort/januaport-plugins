//! Standard-Base64 wie Go `base64.StdEncoding.DecodeString`: Alphabet A–Z a–z
//! 0–9 + /, Auffüllung mit = Pflicht, CR und LF werden übergangen, nicht
//! kanonische Restbits sind erlaubt. Eigene Umsetzung, damit der Wächter keine
//! weitere Abhängigkeit braucht.

pub fn dekodiere(_eingabe: &str) -> Option<Vec<u8>> {
    unimplemented!("S1")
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

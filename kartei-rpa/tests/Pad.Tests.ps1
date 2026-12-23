# JanuaPort kartei-rpa - Tests fuer die vier PAD-Skripte (JanuaPort/januaport#806, #2155).
#
# Jedes Skript wird so gefahren, wie ein Flow es faehrt: Vor der Aktion liegt
# die Uebergabedatei unter dem Benutzerordner, dann laeuft der Skripttext. Der
# Benutzerordner ist in diesen Tests $TestDrive. Der Token kommt aus einem Mock
# des Credential-Managers, der Transport ist gemockt (TestHelfer.ps1).
#
# Invoke-TestPad ersetzt ausserdem Flow-Variablen in Prozentzeichen im
# Skripttext. In den Skripten steht keine - ein Test haelt das fest.
# Das Prozentzeichen steht in diesem Test nur als [char]37.

BeforeAll {
    $script:Wurzel = Split-Path -Parent $PSScriptRoot
    $script:PadOrdner = Join-Path $script:Wurzel 'pad'
    Import-Module (Join-Path $script:Wurzel 'JanuaPort.Kartei.psm1') -Force
    $script:P = [string][char]37
}

AfterAll {
    Remove-Module JanuaPort.Kartei -Force -ErrorAction SilentlyContinue
}

Describe 'PAD-Skripte' {

    BeforeAll {
        . (Join-Path $PSScriptRoot 'TestHelfer.ps1')
        Register-TestTransport

        $script:ProfilVorher = $env:USERPROFILE
        $env:USERPROFILE = [string]$TestDrive

        # Die Zeilenfolge je Uebergabedatei ist der Vertrag mit dem Flow.
        $script:Reihenfolge = @{
            '1-arbeitsliste.ps1'   = @('Modulpfad', 'Endpoint', 'Satzart')
            '2-satz-sperren.ps1'   = @('Modulpfad', 'Endpoint', 'Satzart', 'SatzId', 'Lauf')
            '3-satz-verbuchen.ps1' = @('Modulpfad', 'Endpoint', 'Satzart', 'SatzId', 'Lauf', 'Buchungsnr')
            '4-satz-fehler.ps1'    = @('Modulpfad', 'Endpoint', 'Satzart', 'SatzId', 'Lauf', 'Schritt', 'Meldung')
        }

        function Get-TestUebergabePfad {
            param([string]$Name)
            $ordner = Join-Path (Join-Path $env:USERPROFILE 'JanuaPort') 'uebergabe'
            return (Join-Path $ordner ($Name -replace '\.ps1$', '.txt'))
        }

        function Invoke-TestPad {
            # Schreibt die Uebergabedatei wie der Flow und fuehrt den Text aus.
            # -Inhalt ersetzt den Dateiinhalt, -OhneDatei laesst die Datei weg.
            param(
                [string]$Name, [hashtable]$Werte, [string]$Zeilenende = "`r`n",
                [System.Text.Encoding]$Kodierung = (New-Object System.Text.UTF8Encoding $false),
                [string]$Inhalt, [switch]$OhneDatei
            )
            $text = [System.IO.File]::ReadAllText((Join-Path $script:PadOrdner $Name))
            foreach ($k in $Werte.Keys) { $text = $text.Replace($script:P + $k + $script:P, $Werte[$k]) }
            $ziel = Join-Path $TestDrive $Name
            [System.IO.File]::WriteAllText($ziel, $text)
            if (-not $OhneDatei) {
                if (-not $PSBoundParameters.ContainsKey('Inhalt')) {
                    $zeilen = @(foreach ($n in $script:Reihenfolge[$Name]) { '{0}={1}' -f $n, $Werte[$n] })
                    $Inhalt = ($zeilen -join $Zeilenende) + $Zeilenende
                }
                $datei = Get-TestUebergabePfad $Name
                $null = New-Item -ItemType Directory -Force -Path (Split-Path -Parent $datei)
                [System.IO.File]::WriteAllText($datei, $Inhalt, $Kodierung)
            }
            return (. $ziel)
        }

        function Get-TestWerte {
            param([hashtable]$Mehr = @{})
            $w = @{ Modulpfad = $script:Wurzel; Endpoint = 'https://example.com/mcp'; Satzart = 'zahlungseingang' }
            foreach ($k in $Mehr.Keys) { $w[$k] = $Mehr[$k] }
            return $w
        }

        Mock -CommandName Import-Module -MockWith { }
        Mock -CommandName New-JnptLauf -MockWith { 'TEST-LAUF' }
        Mock -ModuleName JanuaPort.Kartei -CommandName Get-JnptTokenFromCredentialManager -MockWith { 'test-token' }
    }

    BeforeEach {
        Reset-TestTransport
        $alt = Join-Path $env:USERPROFILE 'JanuaPort'
        if (Test-Path -LiteralPath $alt) { Remove-Item -LiteralPath $alt -Recurse -Force }
    }

    AfterAll {
        $env:USERPROFILE = $script:ProfilVorher
        Remove-Variable -Name JnptTest -Scope Global -ErrorAction SilentlyContinue
    }

    Context 'Waechter' {

        It '<_> enthaelt kein Prozentzeichen (der Skripttext ist konstant)' -ForEach @(
            '1-arbeitsliste.ps1', '2-satz-sperren.ps1', '3-satz-verbuchen.ps1', '4-satz-fehler.ps1'
        ) {
            $text = [System.IO.File]::ReadAllText((Join-Path $script:PadOrdner $_))
            $zeilen = @($text -split "`n")
            $treffer = @(for ($i = 0; $i -lt $zeilen.Count; $i++) {
                if ($zeilen[$i].Contains($script:P)) { 'Zeile {0}' -f ($i + 1) }
            })
            ($treffer -join ', ') | Should -BeNullOrEmpty
        }

        It '<_> hat keine Syntaxfehler' -ForEach @(
            '1-arbeitsliste.ps1', '2-satz-sperren.ps1', '3-satz-verbuchen.ps1', '4-satz-fehler.ps1'
        ) {
            $fehler = $null
            $null = [System.Management.Automation.Language.Parser]::ParseFile(
                (Join-Path $script:PadOrdner $_), [ref]$null, [ref]$fehler)
            @($fehler).Count | Should -Be 0
        }

        It 'der Lese-Block ist in allen vier Skripten bis auf Dateiname und Namensliste gleich' {
            $bloecke = @(foreach ($name in ($script:Reihenfolge.Keys | Sort-Object)) {
                $text = [System.IO.File]::ReadAllText((Join-Path $script:PadOrdner $name)) -replace "`r", ''
                $m = [regex]::Match($text, '(?s)\n\$datei = .*?(?=\nImport-Module )')
                $m.Success | Should -BeTrue -Because "$name braucht den Lese-Block vor Import-Module"
                $block = $m.Value.Replace(($name -replace '\.ps1$', '.txt'), '<DATEI>')
                $liste = ($script:Reihenfolge[$name] | ForEach-Object { "'$_'" }) -join ', '
                $block.Contains('$namen = @(' + $liste + ')') | Should -BeTrue -Because "$name traegt die Namensliste"
                $block.Replace('$namen = @(' + $liste + ')', '$namen = @(<NAMEN>)')
            })
            $bloecke.Count | Should -Be 4
            @($bloecke | Sort-Object -Unique -CaseSensitive).Count | Should -Be 1
        }
    }

    Context 'Uebergabedatei' {

        It '<_> bricht ohne Datei ab, bevor etwas geladen oder gesendet wird' -ForEach @(
            '1-arbeitsliste.ps1', '2-satz-sperren.ps1', '3-satz-verbuchen.ps1', '4-satz-fehler.ps1'
        ) {
            $skript = Join-Path $script:PadOrdner $_
            $datei = $_ -replace '\.ps1$', '.txt'
            $meldung = $null
            try { . $skript } catch { $meldung = [string]$_ }

            $meldung | Should -BeLike '*Uebergabedatei fehlt*'
            $meldung | Should -BeLike "*$datei*"
            $meldung | Should -BeLike '*FLOW-VORLAGE*'
            $meldung | Should -BeLike '*Invoke-Lauf.ps1*'
            Should -Invoke -CommandName Import-Module -Times 0 -Exactly
            $global:JnptTest.Aufrufe.Count | Should -Be 0
        }

        It 'eine liegengebliebene Datei eines anderen Schritts wird nicht gelesen' {
            $fremd = Get-TestUebergabePfad '3-satz-verbuchen.ps1'
            $null = New-Item -ItemType Directory -Force -Path (Split-Path -Parent $fremd)
            [System.IO.File]::WriteAllText($fremd, 'x')

            { Invoke-TestPad -Name '2-satz-sperren.ps1' -OhneDatei -Werte (Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF' }) } |
                Should -Throw '*Uebergabedatei fehlt*'

            Test-Path -LiteralPath $fremd | Should -BeTrue
            $global:JnptTest.Aufrufe.Count | Should -Be 0
        }

        It 'die Datei ist geloescht, bevor das Modul geladen wird' {
            $global:JnptTest.Datei = Get-TestUebergabePfad '1-arbeitsliste.ps1'
            Mock -CommandName Import-Module -MockWith {
                $global:JnptTest.DateiBeimImport = Test-Path -LiteralPath $global:JnptTest.Datei
            }
            Add-TestHandschlag
            Add-TestSearch @()
            Add-TestSearch @()

            $null = Invoke-TestPad -Name '1-arbeitsliste.ps1' -Werte (Get-TestWerte)

            Should -Invoke -CommandName Import-Module -Times 1 -Exactly
            $global:JnptTest.DateiBeimImport | Should -BeFalse
        }

        It 'die Datei ist auch dann weg, wenn der Schritt danach scheitert' {
            Add-TestHandschlag
            Add-TestGet (New-TestSatz -Id 's1' -Felder @{ status = 'in_buchung' })

            { Invoke-TestPad -Name '2-satz-sperren.ps1' -Werte (Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF' }) } |
                Should -Throw '*zwischenzeitlich geaendert*'

            Test-Path -LiteralPath (Get-TestUebergabePfad '2-satz-sperren.ps1') | Should -BeFalse
        }

        It 'scheitert das Loeschen, wird nichts geladen und nichts gesendet' {
            Mock -CommandName Remove-Item -MockWith { throw 'Test: Datei ist gesperrt' }

            { Invoke-TestPad -Name '1-arbeitsliste.ps1' -Werte (Get-TestWerte) } |
                Should -Throw '*Datei ist gesperrt*'

            Should -Invoke -CommandName Import-Module -Times 0 -Exactly
            $global:JnptTest.Aufrufe.Count | Should -Be 0
        }

        It 'ein zweiter Durchlauf ohne neue Datei schreibt nichts' {
            Add-TestHandschlag
            Add-TestGet (New-TestSatz -Id 's1' -Felder @{ status = 'in_buchung'; roboter_lauf = 'TEST-LAUF' })
            Add-TestUpdate (New-TestSatz -Id 's1' -Felder @{ status = 'verbucht' })
            $werte = Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF'; Buchungsnr = 'BU-1' }
            $null = Invoke-TestPad -Name '3-satz-verbuchen.ps1' -Werte $werte
            $vorher = $global:JnptTest.Aufrufe.Count

            { Invoke-TestPad -Name '3-satz-verbuchen.ps1' -Werte $werte -OhneDatei } |
                Should -Throw '*Uebergabedatei fehlt*'

            $global:JnptTest.Aufrufe.Count | Should -Be $vorher
            (Get-TestAufrufe 'zahlungseingang_update').Count | Should -Be 1
        }

        It 'falsches Format (<Fall>) bricht ab, ohne den Inhalt zu nennen' -ForEach @(
            @{ Fall = 'leer'; Zeilen = @() }
            @{ Fall = 'Zeile fehlt'; Zeilen = @('Modulpfad=WERTNICHTNENNEN', 'Endpoint=https://example.com/mcp', 'Satzart=a', 'SatzId=s1') }
            @{ Fall = 'falsche Reihenfolge'; Zeilen = @('Endpoint=https://example.com/mcp', 'Modulpfad=WERTNICHTNENNEN', 'Satzart=a', 'SatzId=s1', 'Lauf=l') }
            @{ Fall = 'Text davor'; Zeilen = @('WERTNICHTNENNEN', 'Modulpfad=m', 'Endpoint=https://example.com/mcp', 'Satzart=a', 'SatzId=s1', 'Lauf=l') }
            @{ Fall = 'Modulpfad leer'; Zeilen = @('Modulpfad=', 'Endpoint=https://example.com/mcp', 'Satzart=WERTNICHTNENNEN', 'SatzId=s1', 'Lauf=l') }
            @{ Fall = 'Endpoint leer'; Zeilen = @('Modulpfad=WERTNICHTNENNEN', 'Endpoint= ', 'Satzart=a', 'SatzId=s1', 'Lauf=l') }
            @{ Fall = 'Satzart leer'; Zeilen = @('Modulpfad=WERTNICHTNENNEN', 'Endpoint=https://example.com/mcp', 'Satzart=', 'SatzId=s1', 'Lauf=l') }
            @{ Fall = 'SatzId leer'; Zeilen = @('Modulpfad=WERTNICHTNENNEN', 'Endpoint=https://example.com/mcp', 'Satzart=a', 'SatzId=', 'Lauf=l') }
            @{ Fall = 'Lauf leer'; Zeilen = @('Modulpfad=WERTNICHTNENNEN', 'Endpoint=https://example.com/mcp', 'Satzart=a', 'SatzId=s1', 'Lauf=') }
        ) {
            $meldung = $null
            try {
                $null = Invoke-TestPad -Name '2-satz-sperren.ps1' -Inhalt ($Zeilen -join "`r`n") `
                            -Werte (Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF' })
            } catch { $meldung = [string]$_ }

            $meldung | Should -BeLike '*2-satz-sperren.txt*'
            $meldung | Should -Not -BeLike '*WERTNICHTNENNEN*'
            Should -Invoke -CommandName Import-Module -Times 0 -Exactly
            $global:JnptTest.Aufrufe.Count | Should -Be 0
            Test-Path -LiteralPath (Get-TestUebergabePfad '2-satz-sperren.ps1') | Should -BeFalse
        }

        It 'ein mehrzeiliger Wert kommt woertlich an (Zeilenende <Ende>)' -ForEach @(
            @{ Ende = 'CRLF'; Zeichen = "`r`n" }
            @{ Ende = 'LF'; Zeichen = "`n" }
            @{ Ende = 'CR'; Zeichen = "`r" }
        ) {
            $u = [string][char]0xFC
            $nummer = "BU `"1`" '2' 50$($script:P)$($Zeichen)zweite Zeile $($script:P)x$($script:P)$($Zeichen)Pr$($u)fung"
            Add-TestHandschlag
            Add-TestGet (New-TestSatz -Id 's1' -Felder @{ status = 'in_buchung'; roboter_lauf = 'TEST-LAUF' })
            Add-TestUpdate (New-TestSatz -Id 's1' -Felder @{ status = 'verbucht' })

            $null = Invoke-TestPad -Name '3-satz-verbuchen.ps1' -Zeilenende $Zeichen `
                        -Werte (Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF'; Buchungsnr = $nummer })

            (Get-TestAufrufe 'zahlungseingang_update')[0].Body.params.arguments.buchungs_nr |
                Should -BeExactly $nummer
            Test-Path -LiteralPath (Get-TestUebergabePfad '3-satz-verbuchen.ps1') | Should -BeFalse
        }

        It 'Schritt und Meldung kommen woertlich beim Modul an' {
            $u = [string][char]0xE4
            $meldung = "Fenster `"Buchen`" 'x' 50$($script:P)`r`nzweite Zeile, gesch$($u)tzt"
            Mock -CommandName Connect-JnptKartei -MockWith { [pscustomobject]@{ Satzart = 'zahlungseingang' } }
            Mock -CommandName Set-JnptSatzFehler -MockWith {
                $global:JnptTest.Fehler = @{ Schritt = $Schritt; Meldung = $Meldung }
                [pscustomobject]@{ id = 's1'; status = 'fehler' }
            }

            $null = Invoke-TestPad -Name '4-satz-fehler.ps1' `
                        -Werte (Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF'; Schritt = "Maske $($u) 1"; Meldung = $meldung })

            $global:JnptTest.Fehler.Schritt | Should -BeExactly "Maske $($u) 1"
            $global:JnptTest.Fehler.Meldung | Should -BeExactly $meldung
            Test-Path -LiteralPath (Get-TestUebergabePfad '4-satz-fehler.ps1') | Should -BeFalse
        }

        It 'liest <Kodierung>' -ForEach @(
            @{ Kodierung = 'UTF-8 ohne BOM'; Objekt = (New-Object System.Text.UTF8Encoding $false) }
            @{ Kodierung = 'UTF-8 mit BOM'; Objekt = (New-Object System.Text.UTF8Encoding $true) }
            @{ Kodierung = 'UTF-16 LE mit BOM'; Objekt = [System.Text.Encoding]::Unicode }
        ) {
            $nummer = 'BU-{0}{1}{2}' -f [char]0xE4, [char]0xF6, [char]0xDF
            Add-TestHandschlag
            Add-TestGet (New-TestSatz -Id 's1' -Felder @{ status = 'in_buchung'; roboter_lauf = 'TEST-LAUF' })
            Add-TestUpdate (New-TestSatz -Id 's1' -Felder @{ status = 'verbucht' })

            $null = Invoke-TestPad -Name '3-satz-verbuchen.ps1' -Kodierung $Objekt `
                        -Werte (Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF'; Buchungsnr = $nummer })

            (Get-TestAufrufe 'zahlungseingang_get')[0].Body.params.arguments.id | Should -BeExactly 's1'
            (Get-TestAufrufe 'zahlungseingang_update')[0].Body.params.arguments.buchungs_nr | Should -BeExactly $nummer
            Test-Path -LiteralPath (Get-TestUebergabePfad '3-satz-verbuchen.ps1') | Should -BeFalse
        }

        It 'ein spaeter stehender Wert ueberschreibt keinen frueheren' {
            $nummer = "BU-1`r`nSatzId=anderer`r`nLauf=fremd`r`nModulpfad=woanders`r`nBuchungsnr=2"
            Add-TestHandschlag
            Add-TestGet (New-TestSatz -Id 's1' -Felder @{ status = 'in_buchung'; roboter_lauf = 'TEST-LAUF' })
            Add-TestUpdate (New-TestSatz -Id 's1' -Felder @{ status = 'verbucht' })

            $null = Invoke-TestPad -Name '3-satz-verbuchen.ps1' `
                        -Werte (Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF'; Buchungsnr = $nummer })

            (Get-TestAufrufe 'zahlungseingang_get')[0].Body.params.arguments.id | Should -BeExactly 's1'
            $geschrieben = (Get-TestAufrufe 'zahlungseingang_update')[0].Body.params.arguments
            $geschrieben.buchungs_nr | Should -BeExactly $nummer
            $geschrieben.roboter_lauf | Should -BeExactly 'TEST-LAUF'
            Test-Path -LiteralPath (Get-TestUebergabePfad '3-satz-verbuchen.ps1') | Should -BeFalse
        }
    }

    Context 'Schritt 2: vergebener Satz (#1545)' {

        It 'vergebener Satz ergibt Ausgabe vergeben, kein Fehler (Lock liefert $null)' {
            Add-TestHandschlag
            Mock -CommandName Lock-JnptSatz -MockWith { $null }

            { $script:aus = @(Invoke-TestPad -Name '2-satz-sperren.ps1' -Werte (Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF' })) } |
                Should -Not -Throw

            $script:aus.Count | Should -Be 1
            $script:aus[0] | Should -BeOfType [string]
            $script:aus[0] | Should -Be '{"id":"s1","vergeben":true}'
            Should -Invoke -CommandName Lock-JnptSatz -Times 1 -Exactly
        }

        It 'Konflikt des Kerns: genau eine JSON-Zeile auf stdout, die Log-Zeile des Moduls nicht' {
            Add-TestHandschlag
            Add-TestGet (New-TestSatz -Id 's1')
            Add-TestKonflikt

            # 6>&1 holt die Information-Ausgabe (Write-Host) in die Pipeline:
            # PAD wuerde sie sonst als zweite Zeile vor das JSON setzen.
            $script:aus = @(Invoke-TestPad -Name '2-satz-sperren.ps1' -Werte (Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF' }) 6>&1)

            $script:aus.Count | Should -Be 1
            $script:aus[0] | Should -Be '{"id":"s1","vergeben":true}'
            (Get-TestAufrufe 'zahlungseingang_update').Count | Should -Be 1
        }

        It 'Normalfall traegt vergeben false' {
            Add-TestHandschlag
            Add-TestGet (New-TestSatz -Id 's1')
            Add-TestUpdate (New-TestSatz -Id 's1' -Felder @{ status = 'in_buchung' })

            $j = ConvertFrom-Json (Invoke-TestPad -Name '2-satz-sperren.ps1' -Werte (Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF' }))

            # BeFalse allein liesse auch ein fehlendes Feld (null) durch.
            $j.vergeben | Should -BeOfType [bool]
            $j.vergeben | Should -BeFalse
            $j.id | Should -Be 's1'
        }

        It 'jeder andere Fehler beim Sperren bleibt ein Fehler (ScriptError)' {
            Add-TestHandschlag
            Add-TestGet (New-TestSatz -Id 's1' -Felder @{ status = 'in_buchung' })

            { Invoke-TestPad -Name '2-satz-sperren.ps1' -Werte (Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF' }) } |
                Should -Throw '*zwischenzeitlich geaendert*'
        }
    }

    Context 'Ausgabeformen' {

        It '1-arbeitsliste liefert lauf, anzahl und saetze mit id und Ausgabefeldern' {
            Add-TestHandschlag
            Add-TestSearch @()
            Add-TestSearch @((New-TestSatz -Id 's1'))

            $zeile = Invoke-TestPad -Name '1-arbeitsliste.ps1' -Werte (Get-TestWerte)

            $j = ConvertFrom-Json $zeile
            @($j.PSObject.Properties.Name) | Should -Be @('lauf', 'anzahl', 'saetze')
            $j.lauf | Should -Be 'TEST-LAUF'
            $j.anzahl | Should -Be 1
            @($j.saetze[0].PSObject.Properties.Name) | Should -Be @('id', 'beleg_nummer', 'nummer_art', 'betrag', 'buchungsdatum')
            $j.saetze[0].beleg_nummer | Should -Be '47110'
            Should -Invoke -ModuleName JanuaPort.Kartei -CommandName Get-JnptTokenFromCredentialManager `
                -Times 1 -Exactly -ParameterFilter { $Ziel -eq 'jnpt-roboter' }
        }

        It '1-arbeitsliste liefert bei leerer Liste anzahl 0' {
            Add-TestHandschlag
            Add-TestSearch @()
            Add-TestSearch @()
            $j = ConvertFrom-Json (Invoke-TestPad -Name '1-arbeitsliste.ps1' -Werte (Get-TestWerte))
            $j.anzahl | Should -Be 0
            @($j.saetze).Count | Should -Be 0
        }

        It '2-satz-sperren liefert id und die frisch gelesenen Ausgabefelder' {
            Add-TestHandschlag
            Add-TestGet (New-TestSatz -Id 's1' -Felder @{ betrag = '12.34' })
            Add-TestUpdate (New-TestSatz -Id 's1' -Felder @{ status = 'in_buchung' })

            $zeile = Invoke-TestPad -Name '2-satz-sperren.ps1' -Werte (Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF' })

            $j = ConvertFrom-Json $zeile
            @($j.PSObject.Properties.Name) | Should -Be @('id', 'beleg_nummer', 'nummer_art', 'betrag', 'buchungsdatum', 'vergeben')
            $j.id | Should -Be 's1'
            $j.betrag | Should -Be '12.34'
            $j.vergeben | Should -BeFalse
        }

        It '3-satz-verbuchen liefert id und status verbucht' {
            Add-TestHandschlag
            Add-TestGet (New-TestSatz -Id 's1' -Felder @{ status = 'in_buchung'; roboter_lauf = 'TEST-LAUF' })
            Add-TestUpdate (New-TestSatz -Id 's1' -Felder @{ status = 'verbucht' })

            $zeile = Invoke-TestPad -Name '3-satz-verbuchen.ps1' `
                        -Werte (Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF'; Buchungsnr = 'BU-1' })

            $j = ConvertFrom-Json $zeile
            @($j.PSObject.Properties.Name) | Should -Be @('id', 'status')
            $j.status | Should -Be 'verbucht'
            (Get-TestAufrufe 'zahlungseingang_update')[0].Body.params.arguments.buchungs_nr | Should -Be 'BU-1'
        }

        It '4-satz-fehler liefert id und status fehler, auch bei Prozentzeichen in der Meldung' {
            Add-TestHandschlag
            Add-TestGet (New-TestSatz -Id 's1' -Felder @{ status = 'in_buchung'; roboter_lauf = 'TEST-LAUF' })
            Add-TestUpdate (New-TestSatz -Id 's1' -Felder @{ status = 'fehler' })
            $meldung = 'Fortschritt 50' + $script:P + ' abgebrochen'

            $zeile = Invoke-TestPad -Name '4-satz-fehler.ps1' `
                        -Werte (Get-TestWerte @{ SatzId = 's1'; Lauf = 'TEST-LAUF'; Schritt = 'Maske'; Meldung = $meldung })

            $j = ConvertFrom-Json $zeile
            @($j.PSObject.Properties.Name) | Should -Be @('id', 'status')
            $j.status | Should -Be 'fehler'
            (Get-TestAufrufe 'zahlungseingang_update')[0].Body.params.arguments.fehler_text | Should -Be ('Maske: ' + $meldung)
        }
    }
}

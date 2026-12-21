param([switch]$Mutieren)
# Beide Fehler gehen durch den echten Stdio-Kanal. Nur die Sollprüfung mutieren.
$ErrorActionPreference = 'Stop'
$original = [IO.File]::ReadAllBytes("$PWD/main.go")
function Test-Quittung($mode, $grund) {
    $log = pwsh -NoProfile -File ./run.ps1 $mode 2>&1 | Out-String
    if ($LASTEXITCODE -eq 0 -or $log -notmatch "panic: $grund") {
        throw "Erwartete Abweisung fehlt ($grund) $log"
    }
    Write-Output "$mode abgewiesen ($grund)"
}
foreach ($case in @(@('short','Länge','r.Bytes != size'), @('flip','SHA','r.SHA != want'))) {
    $mode, $grund, $check = $case
    Test-Quittung $mode $grund
    if ($Mutieren) {
        try {
            (Get-Content -Raw main.go).Replace($check, 'false') | Set-Content main.go
            try {
                Test-Quittung $mode $grund
                throw "Mutant überlebt"
            } catch {
                if ($_.Exception.Message -notmatch 'Erwartete Abweisung fehlt' -or
                    $_.Exception.Message -notmatch 'panic: SHA|MiB/s=') { throw }
                Write-Output "Mutant $mode erkannt. $_"
            }
        } finally {
            [IO.File]::WriteAllBytes("$PWD/main.go", $original)
        }
        Test-Quittung $mode $grund
    }
}

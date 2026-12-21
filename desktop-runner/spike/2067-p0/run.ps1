$ErrorActionPreference = 'Stop'
$env:GOOS = 'linux'
$env:CGO_ENABLED = '0'
go build -o probe .
if ($LASTEXITCODE) { throw 'Build' }
$sdk = (Resolve-Path ../../../script-runner/sandbox/bootstrap.py).Path
foreach ($mode in $args) {
    $load = (Get-CimInstance Win32_PerfFormattedData_PerfOS_Processor -Filter "Name='_Total'").PercentProcessorTime
    Write-Output "$(Get-Date -Format o) Windows CPU $load %"
    docker run --rm --pull never --network none --user 65532:65532 --cap-drop ALL --security-opt no-new-privileges -v "${PWD}:/probe" -v "${sdk}:/sdk.py:ro" python:3.12-slim /probe/probe $mode
    if ($LASTEXITCODE) { throw "Fehler in $mode" }
}

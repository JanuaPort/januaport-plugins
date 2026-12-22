$ErrorActionPreference = 'Continue'
[Console]::OutputEncoding = [Text.Encoding]::UTF8
"Sitzung: $((Get-Process -Id $PID).SessionId) interaktiv: $([Environment]::UserInteractive)"
$exe = Join-Path $PWD 'uia-d1.exe'
$ziele = 'std','ableitung','selbst','tk','winforms','wpf','haengt'
foreach ($z in $ziele) {
  "`n===== $z"
  if ($z -in 'winforms','wpf') { $p = Start-Process powershell -ArgumentList '-STA','-ExecutionPolicy','Bypass','-File','ziel.ps1',$z -PassThru -RedirectStandardError "$z.err" }
  else { $p = Start-Process python -ArgumentList 'ziel.py',$z -PassThru -RedirectStandardError "$z.err" }
  if ($z -eq 'haengt') { Start-Sleep 6 }
  & $exe "D1-$z" win32
  if ($z -eq 'haengt') { & $exe "D1-$z" uia 2000 } else { & $exe "D1-$z" uia; & $exe "D1-$z" uia-roh | Select-Object -First 1 }
  if ($z -in 'std','winforms') { python lesen.py "D1-$z" }
  Get-Content "$z.err" -ErrorAction SilentlyContinue
  Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue
}
exit 0

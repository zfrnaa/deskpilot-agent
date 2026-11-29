# Elevated script to set DeskPilotDaemon to Highest RunLevel
$principal = New-ScheduledTaskPrincipal -UserId $env:USERNAME -LogonType Interactive -RunLevel Highest
Set-ScheduledTask -TaskName "DeskPilotDaemon" -Principal $principal
Restart-ScheduledTask -TaskName "DeskPilotDaemon"
Write-Host "DeskPilotDaemon successfully elevated to Highest RunLevel!" -ForegroundColor Green
Start-Sleep -Seconds 2

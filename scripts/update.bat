@echo off
setlocal EnableDelayedExpansion
cd /d "%~dp0"
if not exist "StremioRPC.new.exe" (
  echo Nenhuma atualizacao encontrada ^(StremioRPC.new.exe^).
  pause
  exit /b 1
)
echo Encerrando a versao em execucao...
"StremioRPC.exe" --stop >nul 2>&1
set tries=0
:retry
timeout /t 2 /nobreak >nul
move /y "StremioRPC.new.exe" "StremioRPC.exe" >nul 2>&1
if exist "StremioRPC.new.exe" (
  set /a tries+=1
  if !tries! lss 5 goto retry
  echo Nao foi possivel substituir o StremioRPC.exe ^(ainda em uso^).
  pause
  exit /b 1
)
start "" "StremioRPC.exe"
echo StremioRPC atualizado e iniciado.
timeout /t 3 >nul

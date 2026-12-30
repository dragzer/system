@echo off
title Dragz Server Dev
rem Restart backend dev services (admin-api / jobs-runner) via WSL.
rem Arguments pass straight through to deploy/dev/server.sh, e.g.:
rem   server.bat
rem   server.bat admin-api
pushd "%~dp0"
wsl bash ./server.sh %*
set "RC=%ERRORLEVEL%"
popd
echo.
echo Execution finished. This window will close in 3 seconds.
for /l %%i in (3,-1,1) do (
    echo Countdown: %%i / 3
    ping -n 2 127.0.0.1 >nul
)
exit /b %RC%

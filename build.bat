@echo off
rem Builds dist\PLAYMAK.exe. Usage: build.bat [version]
setlocal
cd /d "%~dp0"
set VERSION=%1
if "%VERSION%"=="" set VERSION=dev
where go >nul 2>nul || (echo Go is not installed: https://go.dev/dl/ & exit /b 1)
if not exist dist mkdir dist
set GOOS=windows
set GOARCH=amd64
set CGO_ENABLED=0
go build -trimpath -ldflags "-H windowsgui -s -w -X main.version=%VERSION%" -o dist\PLAYMAK.exe . || exit /b 1
echo built dist\PLAYMAK.exe (version %VERSION%)

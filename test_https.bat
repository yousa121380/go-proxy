@echo off
echo Testing HTTPS support...
echo.

echo Building...
go build -o bin/server.exe cmd/server/main.go
go build -o bin/client.exe cmd/client/main.go

echo Starting server...
start "QUIC Server" cmd /c "bin\server.exe"
timeout /t 3

echo Starting client...
start "QUIC Client" cmd /c "bin\client.exe"
timeout /t 3

echo === Testing HTTP request ===
curl -x http://localhost:8080 -I http://httpbin.org/ip --max-time 10
echo.

echo === Testing HTTPS request (via CONNECT) ===
curl -x http://localhost:8080 -I https://httpbin.org/ip --max-time 15
echo.

echo === Testing GitHub HTTPS ===
curl -x http://localhost:8080 -I https://www.baidu.com --max-time 15
echo.

echo Cleaning up...
taskkill /f /im server.exe >nul 2>&1
taskkill /f /im client.exe >nul 2>&1

echo Test completed.
pause
@echo off
REM Windows构建脚本

echo Building QUIC Proxy...

REM 创建bin目录
if not exist bin mkdir bin

REM 生成证书
echo Generating TLS certificates...
go run tls\generate.go

REM 构建服务端
echo Building server...
go build -o bin\server.exe cmd\server\main.go

REM 构建客户端
echo Building client...
go build -o bin\client.exe cmd\client\main.go

echo Build completed!
echo Server binary: bin\server.exe
echo Client binary: bin\client.exe

REM 创建启动脚本
echo @echo off > start-server.bat
echo echo Starting QUIC Proxy Server... >> start-server.bat
echo bin\server.exe >> start-server.bat

echo @echo off > start-client.bat
echo echo Starting QUIC Proxy Client... >> start-client.bat
echo bin\client.exe >> start-client.bat

echo Startup scripts created: start-server.bat, start-client.bat
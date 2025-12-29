# QUIC HTTP Proxy

一个基于QUIC协议的HTTP代理程序，包含客户端和服务端。

## 功能特性

- 使用QUIC协议进行数据传输
- HTTP流量代理和转发
- **HTTPS隧道支持**（通过CONNECT方法）
- 支持多路复用和并发连接
- 端到端加密通信
- 配置文件支持

## 项目结构

```
quic-proxy/
├── cmd/
│   ├── client/          # 客户端入口
│   └── server/          # 服务端入口
├── client/              # 客户端实现
├── server/              # 服务端实现
├── common/              # 公共类型定义
├── config/              # 配置管理
├── tls/                 # TLS证书生成
├── go.mod               # Go模块文件
└── config.json          # 配置文件
```

## 安装和运行

### 1. 安装依赖

```bash
go mod tidy
```

### 2. 生成TLS证书

```bash
# 方法1：使用内置命令生成
go run cmd/server/main.go -generate-cert

# 方法2：使用tls工具生成
go run tls/generate.go
```

### 3. 启动服务端

```bash
go run cmd/server/main.go
```

服务端将在 `:4433` 端口监听QUIC连接。

### 4. 启动客户端

```bash
go run cmd/client/main.go
```

客户端将在 `:8080` 端口启动HTTP代理服务器。

## 使用方法

### 配置代理

在你的应用程序或浏览器中设置HTTP代理：
- 代理服务器：`localhost:8080`
- 端口：`8080`

### 测试代理

**方法1：使用curl测试**

```bash
# HTTP测试
curl -x http://localhost:8080 -I http://example.com

# HTTPS测试（通过CONNECT隧道）
curl -x http://localhost:8080 -I https://example.com

# 复杂HTTPS测试
curl -x http://localhost:8080 https://httpbin.org/ip

# GitHub等HTTPS网站
curl -x http://localhost:8080 https://github.com
```

**方法2：运行自动测试脚本**

```bash
# Windows
test.bat

# Linux/Mac  
chmod +x test.sh
./test.sh
```

**方法3：浏览器设置**
1. 在浏览器中设置HTTP代理为 `localhost:8080`
2. 访问网站测试

## 配置说明

配置文件 `config.json` 包含以下选项：

```json
{
  "server": {
    "listen_addr": ":4433",    // 服务端监听地址
    "cert_file": "cert.pem",   // TLS证书文件
    "key_file": "key.pem"      // TLS私钥文件
  },
  "client": {
    "server_addr": "localhost:4433",  // 服务端地址
    "proxy_listen": ":8080"          // 本地代理监听端口
  }
}
```

## 工作原理

1. **客户端**：启动本地HTTP代理服务器（:8080），监听来自应用程序的HTTP/HTTPS请求
2. **QUIC连接**：客户端通过QUIC协议连接到远程服务器（:4433）
3. **数据传输**：请求通过QUIC流传输到服务端
4. **服务端处理**：
   - **HTTP请求**：解析并重新构造HTTP请求，只转发请求体到目标网站
   - **HTTPS请求**：使用CONNECT方法建立TCP隧道，实现HTTPS流量转发
5. **客户端**：接收响应并转发给原始应用程序

**核心特性**：
- **HTTPS隧道支持**：通过CONNECT方法实现HTTPS代理（✅ 完全工作）
- **HTTP请求优化**：正确解析和转发HTTP请求
- **简化架构**：直接传输原始HTTP数据
- **高性能**：QUIC协议提供多路复用和低延迟
- **安全性**：QUIC连接本身已加密，确保代理安全

## 特性

- **高性能**：QUIC协议提供更快的连接建立和更好的拥塞控制
- **安全性**：所有通信都通过TLS加密
- **多路复用**：QUIC天然支持多路复用，提高并发性能
- **低延迟**：QUIC减少了网络往返时间

## 注意事项

- 首次运行需要生成TLS证书
- 确保防火墙允许相应端口的通信
- 服务端和客户端的配置需要匹配
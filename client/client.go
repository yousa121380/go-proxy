package client

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

// QUICProxyClient QUIC代理客户端
type QUICProxyClient struct {
	serverAddr string
	conn       quic.Connection
	connections map[uint32]net.Conn  // 存储客户端连接
	connMu     sync.RWMutex
	nextStreamID uint32
}

// NewQUICProxyClient 创建新的QUIC代理客户端
func NewQUICProxyClient(serverAddr string) *QUICProxyClient {
	return &QUICProxyClient{
		serverAddr: serverAddr,
		connections: make(map[uint32]net.Conn),
		nextStreamID: 1,
	}
}

// Connect 连接到服务端
func (c *QUICProxyClient) Connect() error {
	tlsConf := &tls.Config{
		InsecureSkipVerify: true,
		NextProtos:         []string{"quic-proxy"},
	}

	// 配置QUIC参数
	quicConfig := &quic.Config{
		MaxIdleTimeout:        time.Minute * 5,
		MaxIncomingStreams:    1000,
		MaxIncomingUniStreams: 1000,
		HandshakeIdleTimeout:  time.Second * 10,
		InitialStreamReceiveWindow: 1024 * 1024, // 1MB
		MaxStreamReceiveWindow:     6 * 1024 * 1024, // 6MB
		InitialConnectionReceiveWindow: 2 * 1024 * 1024, // 2MB
		MaxConnectionReceiveWindow:     10 * 1024 * 1024, // 10MB
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	conn, err := quic.DialAddr(ctx, c.serverAddr, tlsConf, quicConfig)
	if err != nil {
		return fmt.Errorf("failed to connect to server: %v", err)
	}

	c.conn = conn
	
	log.Printf("Connected to QUIC proxy server at %s", c.serverAddr)
	return nil
}

// Disconnect 断开连接
func (c *QUICProxyClient) Disconnect() {
	if c.conn != nil {
		c.conn.CloseWithError(0, "")
	}
}



// ProxyHTTP 启动HTTP代理服务器
func (c *QUICProxyClient) ProxyHTTP(listenAddr string) error {
	listener, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %v", listenAddr, err)
	}
	defer listener.Close()

	log.Printf("HTTP proxy server listening on %s", listenAddr)

	for {
		clientConn, err := listener.Accept()
		if err != nil {
			log.Printf("Error accepting client connection: %v", err)
			continue
		}

		go c.handleClientConnection(clientConn)
	}
}

// handleClientConnection 处理客户端连接
func (c *QUICProxyClient) handleClientConnection(clientConn net.Conn) {
	defer clientConn.Close()

	// 读取HTTP请求的第一行
	reader := bufio.NewReader(clientConn)
	firstLine, err := reader.ReadString('\n')
	if err != nil {
		log.Printf("Error reading request line: %v", err)
		return
	}

	// 检查是否是CONNECT请求（HTTPS）
	parts := strings.Fields(firstLine)
	if len(parts) < 2 {
		log.Printf("Invalid request line: %s", firstLine)
		return
	}

	method := parts[0]
	
	if method == "CONNECT" {
		// 处理HTTPS CONNECT请求
		c.handleConnectRequest(clientConn, reader, firstLine, parts[1])
		return
	}

	// 处理普通HTTP请求
	c.handleHTTPRequest(clientConn, reader, firstLine)
}

// handleConnectRequest 处理HTTPS CONNECT请求
func (c *QUICProxyClient) handleConnectRequest(clientConn net.Conn, reader *bufio.Reader, firstLine, target string) {
	log.Printf("HTTPS CONNECT to %s", target)

	// 读取并转发CONNECT请求的头部
	reqData := []byte(firstLine)
	buf := make([]byte, 1024)
	
	for {
		n, err := reader.Read(buf)
		if err != nil {
			break
		}
		reqData = append(reqData, buf[:n]...)
		if strings.Contains(string(reqData), "\r\n\r\n") {
			break
		}
	}

	// 创建QUIC流
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	
	stream, err := c.conn.OpenStreamSync(ctx)
	if err != nil {
		log.Printf("Error opening stream: %v", err)
		return
	}
	defer stream.Close()

	// 转发CONNECT请求到服务器
	_, err = stream.Write(reqData)
	if err != nil {
		log.Printf("Error sending CONNECT: %v", err)
		return
	}

	// 双向数据转发
	done := make(chan bool, 2)
	
	// 客户端 -> 服务器
	go func() {
		defer func() { done <- true }()
		buf := make([]byte, 32768)
		for {
			n, err := clientConn.Read(buf)
			if err != nil {
				return
			}
			_, err = stream.Write(buf[:n])
			if err != nil {
				return
			}
		}
	}()

	// 服务器 -> 客户端
	go func() {
		defer func() { done <- true }()
		buf := make([]byte, 32768)
		for {
			n, err := stream.Read(buf)
			if err != nil {
				return
			}
			_, err = clientConn.Write(buf[:n])
			if err != nil {
				return
			}
		}
	}()

	<-done
}

// handleHTTPRequest 处理普通HTTP请求
func (c *QUICProxyClient) handleHTTPRequest(clientConn net.Conn, reader *bufio.Reader, firstLine string) {
	log.Printf("Client handling HTTP request: %s", firstLine)
	
	// 读取剩余的头部
	headers := make([]byte, 0)
	buf := make([]byte, 1024)
	
	for {
		n, err := reader.Read(buf)
		if err != nil {
			if err == io.EOF {
				break
			}
			log.Printf("Error reading headers: %v", err)
			return
		}
		headers = append(headers, buf[:n]...)
		if strings.Contains(string(headers), "\r\n\r\n") {
			break
		}
	}

	// 构建完整请求数据
	reqData := append([]byte(firstLine), headers...)
	
	// 检查是否有请求体
	parts := strings.Fields(firstLine)
	if len(parts) >= 2 {
		method := parts[0]
		if method == "POST" || method == "PUT" {
			// 读取Content-Length
			headersStr := string(headers)
			contentLength := 0
			for _, line := range strings.Split(headersStr, "\r\n") {
				if strings.HasPrefix(strings.ToLower(line), "content-length:") {
					_, err := fmt.Sscanf(line, "Content-Length: %d", &contentLength)
					if err == nil && contentLength > 0 {
						break
					}
				}
			}
			
			// 读取请求体
			if contentLength > 0 {
				bodyBuf := make([]byte, contentLength)
				n, err := io.ReadFull(reader, bodyBuf)
				if err != nil {
					log.Printf("Error reading request body: %v", err)
					return
				}
				reqData = append(reqData, bodyBuf[:n]...)
			}
		}
	}

	// 创建QUIC流
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	
	stream, err := c.conn.OpenStreamSync(ctx)
	if err != nil {
		log.Printf("Error opening stream: %v", err)
		return
	}
	defer stream.Close()

	// 转发请求到服务器
	_, err = stream.Write(reqData)
	if err != nil {
		log.Printf("Error sending request: %v", err)
		return
	}
	log.Printf("Sent %d bytes to server", len(reqData))

	// 转发响应回客户端
	buf = make([]byte, 32768)
	totalBytes := 0
	for {
		n, err := stream.Read(buf)
		if err != nil {
			if err != io.EOF {
				log.Printf("Error reading response: %v", err)
			}
			break
		}
		_, err = clientConn.Write(buf[:n])
		if err != nil {
			log.Printf("Error writing to client: %v", err)
			break
		}
		totalBytes += n
	}
	log.Printf("Sent %d bytes to client", totalBytes)
}

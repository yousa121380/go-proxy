package server

import (
	"bytes"
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

// QUICProxyServer QUIC代理服务器
type QUICProxyServer struct {
	listener   *quic.Listener
	clients    map[string]quic.Connection
	clientMu   sync.RWMutex
	httpClient *http.Client
}

// NewQUICProxyServer 创建新的QUIC代理服务器
func NewQUICProxyServer() *QUICProxyServer {
	return &QUICProxyServer{
		clients: make(map[string]quic.Connection),
		httpClient: &http.Client{
			Timeout: 0, // 不设置超时，让请求自然完成
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				// 禁止自动重定向，让客户端自己处理
				return http.ErrUseLastResponse
			},
			Transport: &http.Transport{
				DisableKeepAlives: false,
				MaxIdleConns:      100,
				IdleConnTimeout:   90 * time.Second,
				// 确保响应体不被提前关闭
				ResponseHeaderTimeout: 0,
				DisableCompression:    false,
			},
		},
	}
}

// Start 启动服务器
func (s *QUICProxyServer) Start(listenAddr string, certFile, keyFile string) error {
	cert, err := LoadTLSCert(certFile, keyFile)
	if err != nil {
		return fmt.Errorf("failed to load TLS certificate: %v", err)
	}

	tlsConf := &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"quic-proxy"},
	}

	// 配置QUIC参数
	quicConfig := &quic.Config{
		MaxIdleTimeout:        time.Minute * 5,
		MaxIncomingStreams:    1000,
		MaxIncomingUniStreams: 1000,
		HandshakeIdleTimeout:  time.Second * 15,
		InitialStreamReceiveWindow: 1024 * 1024, // 1MB
		MaxStreamReceiveWindow:     6 * 1024 * 1024, // 6MB
		InitialConnectionReceiveWindow: 2 * 1024 * 1024, // 2MB
		MaxConnectionReceiveWindow:     10 * 1024 * 1024, // 10MB
	}

	listener, err := quic.ListenAddr(listenAddr, tlsConf, quicConfig)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %v", listenAddr, err)
	}

	s.listener = listener
	log.Printf("QUIC proxy server listening on %s", listenAddr)

	for {
		conn, err := listener.Accept(context.Background())
		if err != nil {
			log.Printf("Error accepting connection: %v", err)
			continue
		}

		go s.handleConnection(conn)
	}
}

// Stop 停止服务器
func (s *QUICProxyServer) Stop() {
	if s.listener != nil {
		s.listener.Close()
	}
}

// handleConnection 处理客户端连接
func (s *QUICProxyServer) handleConnection(conn quic.Connection) {
	defer conn.CloseWithError(0, "")
	
	clientAddr := conn.RemoteAddr().String()
	log.Printf("New client connected from %s", clientAddr)

	s.clientMu.Lock()
	s.clients[clientAddr] = conn
	s.clientMu.Unlock()

	defer func() {
		s.clientMu.Lock()
		delete(s.clients, clientAddr)
		s.clientMu.Unlock()
		log.Printf("Client %s disconnected", clientAddr)
	}()

	for {
		stream, err := conn.AcceptStream(context.Background())
		if err != nil {
			log.Printf("Error accepting stream from %s: %v", clientAddr, err)
			return
		}

		go s.handleStream(stream, clientAddr)
	}
}

// handleStream 处理流
func (s *QUICProxyServer) handleStream(stream quic.Stream, clientAddr string) {
	defer stream.Close()

	// 读取HTTP请求第一行以确定请求类型
	reader := bufio.NewReader(stream)
	firstLine, err := reader.ReadString('\n')
	if err != nil {
		log.Printf("Error reading first line: %v", err)
		return
	}

	parts := strings.Fields(firstLine)
	if len(parts) < 3 {
		log.Printf("Invalid HTTP request line: %s", firstLine)
		return
	}

	method := parts[0]
	
	// 处理CONNECT方法（HTTPS隧道）
	if method == "CONNECT" {
		s.handleConnectRequest(reader, parts[1], stream)
		return
	}

	// 处理普通HTTP请求
	s.handleHTTPRequest(reader, firstLine, stream)
}

// handleConnectRequest 处理HTTPS CONNECT请求
func (s *QUICProxyServer) handleConnectRequest(reader *bufio.Reader, target string, stream quic.Stream) {
	log.Printf("CONNECT request to %s", target)
	
	// 读取并丢弃CONNECT请求的剩余头部
	_, err := reader.ReadString('\n')
	for err == nil {
		line, _ := reader.ReadString('\n')
		if line == "\r\n" || line == "\n" {
			break
		}
	}

	// 发送200 OK响应建立隧道
	_, err = stream.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
	if err != nil {
		log.Printf("Error sending CONNECT response: %v", err)
		return
	}

	// 建立到目标服务器的TCP连接
	conn, err := net.DialTimeout("tcp", target, 10*time.Second)
	if err != nil {
		log.Printf("Failed to connect to %s: %v", target, err)
		return
	}
	defer conn.Close()

	// 双向数据转发
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	
	// 从QUIC流到TCP连接的数据转发
	go func() {
		defer cancel()
		buf := make([]byte, 32768)
		for {
			select {
			case <-ctx.Done():
				return
			default:
				stream.SetReadDeadline(time.Now().Add(30 * time.Second))
				n, err := stream.Read(buf)
				if err != nil {
					return
				}
				conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
				_, err = conn.Write(buf[:n])
				if err != nil {
					return
				}
			}
		}
	}()

	// 从TCP连接到QUIC流的数据转发
	buf := make([]byte, 32768)
	for {
		select {
		case <-ctx.Done():
			return
		default:
			conn.SetReadDeadline(time.Now().Add(30 * time.Second))
			n, err := conn.Read(buf)
			if err != nil {
				return
			}
			stream.SetWriteDeadline(time.Now().Add(30 * time.Second))
			_, err = stream.Write(buf[:n])
			if err != nil {
				return
			}
		}
	}
}

// handleHTTPRequest 处理普通HTTP请求
func (s *QUICProxyServer) handleHTTPRequest(reader *bufio.Reader, firstLine string, stream quic.Stream) {
	log.Printf("Handling HTTP request: %s", firstLine)
	
	// 解析第一行
	parts := strings.Fields(firstLine)
	if len(parts) < 3 {
		log.Printf("Invalid HTTP request line: %s", firstLine)
		return
	}

	method := parts[0]
	urlStr := parts[1]
	log.Printf("Method: %s, URL: %s", method, urlStr)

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

	// 确定目标URL
	var targetURL string
	if strings.HasPrefix(urlStr, "http://") || strings.HasPrefix(urlStr, "https://") {
		// 绝对URL
		targetURL = urlStr
	} else {
		// 相对URL，需要从Host头获取
		headersStr := string(headers)
		host := ""
		for _, line := range strings.Split(headersStr, "\r\n") {
			if strings.HasPrefix(strings.ToLower(line), "host:") {
				host = strings.TrimSpace(line[5:])
				break
			}
		}
		if host == "" {
			log.Printf("No Host header found in request")
			return
		}
		targetURL = "http://" + host + urlStr
	}
	
	log.Printf("Target URL: %s", targetURL)

	// 读取请求体（如果有）
	var bodyData []byte
	if method == "POST" || method == "PUT" || method == "PATCH" {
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
			bodyData = bodyBuf[:n]
		} else if strings.Contains(headersStr, "Transfer-Encoding: chunked") {
			// 处理分块传输
			chunkedBody := make([]byte, 0)
			tempBuf := make([]byte, 1024)
			for {
				n, err := reader.Read(tempBuf)
				if err != nil {
					break
				}
				chunkedBody = append(chunkedBody, tempBuf[:n]...)
				// 简单检查是否读到0\r\n\r\n（结束标记）
				if len(chunkedBody) > 5 && strings.HasSuffix(string(chunkedBody), "\r\n0\r\n\r\n") {
					break
				}
			}
			bodyData = chunkedBody
		}
	}
	
	log.Printf("Request body length: %d", len(bodyData))

	// 创建HTTP请求（只发送请求体，不是整个原始请求）
	var reqBody io.Reader
	if len(bodyData) > 0 {
		reqBody = bytes.NewReader(bodyData)
	}

	req, err := http.NewRequest(method, targetURL, reqBody)
	if err != nil {
		log.Printf("Error creating HTTP request: %v", err)
		return
	}
	
	log.Printf("Created HTTP request to %s", targetURL)

	// 复制头部（跳过Host头，Go会自动设置）
	headersStr := string(headers)
	for _, line := range strings.Split(headersStr, "\r\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) == 2 {
			name := strings.TrimSpace(parts[0])
			value := strings.TrimSpace(parts[1])
			// 跳过Host、Proxy-相关和Connection头
			if !strings.EqualFold(name, "Host") && 
			   !strings.HasPrefix(name, "Proxy-") && 
			   !strings.EqualFold(name, "Connection") {
				req.Header.Add(name, value)
			}
		}
	}

	// 如果有请求体，需要设置Content-Length
	if len(bodyData) > 0 {
		req.ContentLength = int64(len(bodyData))
	}

	// 发送请求
	resp, err := s.httpClient.Do(req)
	if err != nil {
		log.Printf("Error making HTTP request to %s: %v", targetURL, err)
		errorMsg := fmt.Sprintf("HTTP/1.1 502 Bad Gateway\r\n\r\nProxy Error: %v", err)
		stream.Write([]byte(errorMsg))
		return
	}
	
	log.Printf("Got response: %d %s, ContentLength: %d", resp.StatusCode, resp.Status, resp.ContentLength)
	defer resp.Body.Close()

	// 构造HTTP响应状态行
	statusLine := fmt.Sprintf("HTTP/1.1 %d %s\r\n", resp.StatusCode, resp.Status)
	_, err = stream.Write([]byte(statusLine))
	if err != nil {
		log.Printf("Error writing status line: %v", err)
		return
	}

	// 复制响应头
	for name, values := range resp.Header {
		for _, value := range values {
			headerLine := fmt.Sprintf("%s: %s\r\n", name, value)
			_, err = stream.Write([]byte(headerLine))
			if err != nil {
				log.Printf("Error writing header: %v", err)
				return
			}
		}
	}

	// 空行标记头部结束
	_, err = stream.Write([]byte("\r\n"))
	if err != nil {
		log.Printf("Error writing header terminator: %v", err)
		return
	}

	log.Printf("Sent response headers, now reading body...")

	// 使用io.Copy直接复制响应体到stream
	totalBytes, err := io.Copy(stream, resp.Body)
	if err != nil {
		log.Printf("Error copying response body: %v (copied %d bytes)", err, totalBytes)
	} else {
		log.Printf("Successfully copied %d bytes of response", totalBytes)
	}

	log.Printf("Response body closed")
}





// LoadTLSCert 加载TLS证书
func LoadTLSCert(certFile, keyFile string) (tls.Certificate, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return tls.Certificate{}, err
	}
	return cert, nil
}
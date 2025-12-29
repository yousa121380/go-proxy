package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"flag"
	"log"
	"math/big"
	"os"
	"os/signal"
	"quic-proxy/config"
	"quic-proxy/server"
	"syscall"
	"time"
)

func main() {
	var configFile = flag.String("config", "config.json", "Configuration file")
	var generateCert = flag.Bool("generate-cert", false, "Generate self-signed certificate")
	flag.Parse()

	if *generateCert {
		// 生成自签名证书
		log.Println("Generating self-signed certificate...")
		privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			log.Fatalf("Failed to generate private key: %v", err)
		}

		template := x509.Certificate{
			SerialNumber: big.NewInt(1),
			Subject: pkix.Name{
				Organization: []string{"QUIC Proxy"},
				CommonName:   "localhost",
			},
			NotBefore:             time.Now(),
			NotAfter:              time.Now().Add(365 * 24 * time.Hour),
			KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
			ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			BasicConstraintsValid: true,
			DNSNames:              []string{"localhost", "127.0.0.1"},
		}

		certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &privateKey.PublicKey, privateKey)
		if err != nil {
			log.Fatalf("Failed to create certificate: %v", err)
		}

		certOut, err := os.Create("cert.pem")
		if err != nil {
			log.Fatalf("Failed to create cert.pem: %v", err)
		}
		defer certOut.Close()
		pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: certDER})

		keyOut, err := os.OpenFile("key.pem", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
		if err != nil {
			log.Fatalf("Failed to create key.pem: %v", err)
		}
		defer keyOut.Close()

		privateKeyBytes, err := x509.MarshalECPrivateKey(privateKey)
		if err != nil {
			log.Fatalf("Failed to marshal private key: %v", err)
		}
		pem.Encode(keyOut, &pem.Block{Type: "EC PRIVATE KEY", Bytes: privateKeyBytes})

		log.Println("Certificate generated: cert.pem, key.pem")
		return
	}

	// 加载配置
	cfg, err := config.LoadConfig(*configFile)
	if err != nil {
		log.Printf("Failed to load config file, using default config: %v", err)
		cfg = config.DefaultConfig()
		// 保存默认配置
		err = config.SaveConfig(cfg, *configFile)
		if err != nil {
			log.Printf("Failed to save default config: %v", err)
		}
	}

	// 检查证书文件是否存在
	if _, err := os.Stat(cfg.Server.CertFile); os.IsNotExist(err) {
		log.Fatalf("Certificate file not found: %s. Run with -generate-cert flag to create one.", cfg.Server.CertFile)
	}
	if _, err := os.Stat(cfg.Server.KeyFile); os.IsNotExist(err) {
		log.Fatalf("Key file not found: %s. Run with -generate-cert flag to create one.", cfg.Server.KeyFile)
	}

	// 创建并启动服务器
	srv := server.NewQUICProxyServer()

	// 设置信号处理
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-sigChan
		log.Println("Shutting down server...")
		srv.Stop()
		os.Exit(0)
	}()

	log.Printf("Starting QUIC proxy server on %s", cfg.Server.ListenAddr)
	err = srv.Start(cfg.Server.ListenAddr, cfg.Server.CertFile, cfg.Server.KeyFile)
	if err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}
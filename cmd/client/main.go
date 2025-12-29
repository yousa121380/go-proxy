package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"quic-proxy/client"
	"quic-proxy/config"
	"syscall"
)

func main() {
	var configFile = flag.String("config", "config.json", "Configuration file")
	flag.Parse()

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

	// 创建客户端
	client := client.NewQUICProxyClient(cfg.Client.ServerAddr)

	// 连接到服务器
	log.Printf("Connecting to QUIC proxy server at %s", cfg.Client.ServerAddr)
	err = client.Connect()
	if err != nil {
		log.Fatalf("Failed to connect to server: %v", err)
	}
	defer client.Disconnect()

	// 设置信号处理
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-sigChan
		log.Println("Shutting down client...")
		client.Disconnect()
		os.Exit(0)
	}()

	// 启动HTTP代理服务器
	log.Printf("Starting HTTP proxy server on %s", cfg.Client.ProxyListen)
	err = client.ProxyHTTP(cfg.Client.ProxyListen)
	if err != nil {
		log.Fatalf("Failed to start HTTP proxy: %v", err)
	}
}
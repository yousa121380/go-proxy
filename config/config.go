package config

import (
	"encoding/json"
	"fmt"
	"os"
)

// Config 配置结构
type Config struct {
	Server ServerConfig `json:"server"`
	Client ClientConfig `json:"client"`
}

// ServerConfig 服务器配置
type ServerConfig struct {
	ListenAddr string `json:"listen_addr"`
	CertFile   string `json:"cert_file"`
	KeyFile    string `json:"key_file"`
}

// ClientConfig 客户端配置
type ClientConfig struct {
	ServerAddr   string `json:"server_addr"`
	ProxyListen  string `json:"proxy_listen"`
}

// LoadConfig 加载配置文件
func LoadConfig(filename string) (*Config, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %v", err)
	}

	var config Config
	err = json.Unmarshal(data, &config)
	if err != nil {
		return nil, fmt.Errorf("failed to parse config file: %v", err)
	}

	return &config, nil
}

// SaveConfig 保存配置文件
func SaveConfig(config *Config, filename string) error {
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal config: %v", err)
	}

	err = os.WriteFile(filename, data, 0644)
	if err != nil {
		return fmt.Errorf("failed to write config file: %v", err)
	}

	return nil
}

// DefaultConfig 返回默认配置
func DefaultConfig() *Config {
	return &Config{
		Server: ServerConfig{
			ListenAddr: ":4433",
			CertFile:   "cert.pem",
			KeyFile:    "key.pem",
		},
		Client: ClientConfig{
			ServerAddr:  "localhost:4433",
			ProxyListen: ":8080",
		},
	}
}
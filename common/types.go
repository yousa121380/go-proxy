package common

import (
	"encoding/binary"
	"fmt"
)

// 消息类型
const (
	MsgTypeHTTPRequest  = 0x01
	MsgTypeHTTPResponse = 0x02
	MsgTypeData         = 0x03
	MsgTypeClose        = 0x04
)

// ProxyMessage 代理消息结构
type ProxyMessage struct {
	Type    uint8
	StreamID uint32
	Data    []byte
}

// Serialize 序列化消息
func (m *ProxyMessage) Serialize() []byte {
	if len(m.Data) > 65535 {
		// 如果数据太大，进行分割
		panic("data too large")
	}
	
	buf := make([]byte, 7+len(m.Data))
	buf[0] = m.Type
	binary.BigEndian.PutUint32(buf[1:5], m.StreamID)
	binary.BigEndian.PutUint16(buf[5:7], uint16(len(m.Data)))
	copy(buf[7:], m.Data)
	return buf
}

// Deserialize 反序列化消息
func Deserialize(data []byte) (*ProxyMessage, error) {
	if len(data) < 7 {
		return nil, fmt.Errorf("invalid message length")
	}
	
	msg := &ProxyMessage{
		Type:    data[0],
		StreamID: binary.BigEndian.Uint32(data[1:5]),
	}
	
	dataLen := binary.BigEndian.Uint16(data[5:7])
	if int(dataLen) > len(data)-7 {
		return nil, fmt.Errorf("invalid data length")
	}
	
	msg.Data = make([]byte, dataLen)
	copy(msg.Data, data[7:7+dataLen])
	
	return msg, nil
}
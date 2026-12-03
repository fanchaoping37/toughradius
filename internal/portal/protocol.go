// Package portal implements the Huawei / CMCC Portal V2 UDP protocol.
// Portal V2 uses a 16-byte fixed header followed by TLV attributes. The
// protocol has no packet-level MD5 Authenticator; MD5 is used only by CHAP
// when calculating the ChapPassWord attribute.
package portal

import (
	"bytes"
	"crypto/md5" //nolint:gosec // Portal CHAP password calculation requires MD5
	"encoding/binary"
	"errors"
	"fmt"
	"net"

	"github.com/talkincode/toughradius/v9/pkg/common"
)

// Protocol constants. "Portal V2" is the protocol edition; the on-wire
// Ver field defined by QB-D-026-2008 remains 0x01.
const (
	VersionV1       byte = 0x01
	VersionV2       byte = VersionV1 // compatibility alias; Portal V2 wire Ver is 1
	HeaderLen            = 16
	HeaderLenV2          = HeaderLen // compatibility alias
	MaxPacketLen         = 1024
	MaxAttrValueLen      = 253
)

// MessageType identifies a Portal message.
type MessageType byte

const (
	TypeReqChallenge MessageType = 0x01 // Portal → NAS
	TypeAckChallenge MessageType = 0x02 // NAS → Portal
	TypeReqAuth      MessageType = 0x03 // Portal → NAS
	TypeAckAuth      MessageType = 0x04 // NAS → Portal
	TypeReqLogout    MessageType = 0x05 // Portal → NAS
	TypeAckLogout    MessageType = 0x06 // NAS → Portal
	TypeAffAckAuth   MessageType = 0x07 // Portal → NAS (no reply expected)
	TypeNtfLogout    MessageType = 0x08 // NAS → Portal (forced logout)
	TypeReqInfo      MessageType = 0x09 // Portal → NAS
	TypeAckInfo      MessageType = 0x0a // NAS → Portal
	TypeAckNtfLogout MessageType = 0x0e // Portal → NAS (optional)
	TypeUserSyn      MessageType = 0x10
	TypeAckUserSyn   MessageType = 0x11
	TypeReqMacBindingInfo MessageType = 0x30 // NAS → Portal, MAC binding lookup (type 48)
	TypeAckMacBindingInfo MessageType = 0x31 // Portal → NAS, MAC binding lookup response (type 49)

	// Deprecated aliases retain source compatibility with earlier MAC_QUERY naming.
	TypeMacQuery    = TypeReqMacBindingInfo
	TypeAckMacQuery = TypeAckMacBindingInfo
	TypeStatusNotify MessageType = 0x81 // NAS → Portal (keepalive)
	TypeAckStatus    MessageType = 0x82 // Portal → NAS
)

func (t MessageType) String() string {
	switch t {
	case TypeReqChallenge:
		return "REQ_CHALLENGE"
	case TypeAckChallenge:
		return "ACK_CHALLENGE"
	case TypeReqAuth:
		return "REQ_AUTH"
	case TypeAckAuth:
		return "ACK_AUTH"
	case TypeReqLogout:
		return "REQ_LOGOUT"
	case TypeAckLogout:
		return "ACK_LOGOUT"
	case TypeAffAckAuth:
		return "AFF_ACK_AUTH"
	case TypeNtfLogout:
		return "NTF_LOGOUT"
	case TypeReqInfo:
		return "REQ_INFO"
	case TypeAckInfo:
		return "ACK_INFO"
	case TypeAckNtfLogout:
		return "ACK_NTF_LOGOUT"
	case TypeStatusNotify:
		return "STATUS_NOTIFY"
	case TypeAckStatus:
		return "ACK_STATUS_NOTIFY"
	case TypeReqMacBindingInfo:
		return "REQ_MACBINDING_INFO"
	case TypeAckMacBindingInfo:
		return "ACK_MACBINDING_INFO"
	default:
		return fmt.Sprintf("TYPE_0x%02x", byte(t))
	}
}

// Authent// Protocol constants. "Portal V2" is the protocol edition; the on-wire
// Ver field defined by QB-D-026-2008 remains 0x01.
const (
	VersionV1       byte = 0x01
	VersionV2       byte = VersionV1 // compatibility alias; Portal V2 wire Ver is 1
	HeaderLen            = 16
	HeaderLenV2          = HeaderLen // compatibility alias
	MaxPacketLen         = 1024
	MaxAttrValueLen      = 253
)

// MessageType identifies a Portal message.
type MessageType byte

const (
	TypeReqChallenge MessageType = 0x01 // Portal → NAS
	TypeAckChallenge MessageType = 0x02 // NAS → Portal
	TypeReqAuth      MessageType = 0x03 // Portal → NAS
	TypeAckAuth      MessageType = 0x04 // NAS → Portal
	TypeReqLogout    MessageType = 0x05 // Portal → NAS
	TypeAckLogout    MessageType = 0x06 // NAS → Portal
	TypeAffAckAuth   MessageType = 0x07 // Portal → NAS (no reply expected)
	TypeNtfLogout    MessageType = 0x08 // NAS → Portal (forced logout)
	TypeReqInfo      MessageType = 0x09 // Portal → NAS
	TypeAckInfo      MessageType = 0x0a // NAS → Portal
	TypeAckNtfLogout MessageType = 0x0e // Portal → NAS (optional)
	TypeUserSyn      MessageType = 0x10
	TypeAckUserSyn   MessageType = 0x11
	TypeReqMacBindingInfo MessageType = 0x30 // NAS → Portal, MAC binding lookup (type 48)
	TypeAckMacBindingInfo MessageType = 0x31 // Portal → NAS, MAC binding lookup response (type 49)

	// Deprecated aliases retain source compatibility with earlier MAC_QUERY naming.
	TypeMacQuery    = TypeReqMacBindingInfo
	TypeAckMacQuery = TypeAckMacBindingInfo
	TypeStatusNotify MessageType = 0x81 // NAS → Portal (keepalive)
	TypeAckStatus    MessageType = 0x82 // Portal → NAS
)

func (t MessageType) String() string {
	switch t {
	case TypeReqChallenge:
		return "REQ_CHALLENGE"
	case TypeAckChallenge:
		return "ACK_CHALLENGE"
	case TypeReqAuth:
		return "REQ_AUTH"
	case TypeAckAuth:
		return "ACK_AUTH"
	case TypeReqLogout:
		return "REQ_LOGOUT"
	case TypeAckLogout:
		return "ACK_LOGOUT"
	case TypeAffAckAuth:
		return "AFF_ACK_AUTH"
	case TypeNtfLogout:
		return "NTF_LOGOUT"
	case TypeReqInfo:
		return "REQ_INFO"
	case TypeAckInfo:
		return "ACK_INFO"
	case TypeAckNtfLogout:
		return "ACK_NTF_LOGOUT"
	case TypeStatusNotify:
		return "STATUS_NOTIFY"
	case TypeAckStatus:
		return "ACK_STATUS_NOTIFY"
	case TypeReqMacBindingInfo:
		return "REQ_MACBINDING_INFO"
	case TypeAckMacBindingInfo:
		return "ACK_MACBINDING_INFO"
	default:
		return fmt.Sprintf("TYPE_0x%02x", byte(t))
	}
}

// Authentication modes, meaningful for REQ_AUTH only.
const (
	AuthChap byte = 0x00
	AuthPap  byte = 0x01
)

// Attribute types.
const (
	AttrUserName      byte = 0x01
	AttrPassword      byte = 0x02
	AttrChallenge     byte = 0x03
	AttrChapPassword  byte = 0x04
	AttrTextInfo      byte = 0x05
	AttrUpLinkFlux    byte = 0x06
	AttrDownLinkFlux  byte = 0x07
	AttrPort          byte = 0x08
	AttrBasIP         byte = 0x0a
	AttrUserMac       byte = 0x0b
	AttrNASID         byte = 0x30
	AttrUserPrivateIP byte = 0x0d
	AttrWebAuthenInfo byte = 0x40
	AttrUserIPv6      byte = 0xf1
)

// ErrCode values. Interpretation depends on the message type.
const (
	ErrSuccess         byte = 0x00
	ErrReject          byte = 0x01
	ErrLinkEstablished byte = 0x02 // user already online — treat as success
	ErrAuthenticating  byte = 0x03
	ErrFailed          byte = 0x04
	ErrOnlineLimit     byte = 0x05
	ErrOtherAuth       byte = 0x06
	ErrUserNotFound    byte = 0xfd
)

// Header contains the 16-byte Portal fixed-header fields.
type Header struct {
	Version  byte
	Type     MessageType
	AuthType byte
	Reserved byte
	SerialNo uint16
	ReqID    uint16
	UserIP   net.IP // IPv4, 4 bytes
	UserPort uint16
	ErrCode  byte
	AttrNum  byte
}

// AVP is one Portal TLV attribute. Length on the wire is len(Value)+2.
type AVP struct {
	Type  byte
	Value []byte
}

// Packet is a complete Portal V2 message.
type Packet struct {
	Header
	Attributes []AVP
}

// NewPacket builds a Portal V2 packet using the protocol-defined wire version.
func NewPacket(typ MessageType, authType byte, serial, reqID uint16, userIP net.IP, errCode byte) *Packet {
	return &Packet{Header: Header{
		Version:  VersionV1,
		Type:     typ,
		AuthType: authType,
		SerialNo: serial,
		ReqID:    reqID,
		UserIP:   userIP.To4(),
		ErrCode:  errCode,
	}}
}

// AddAttr appends an attribute, enforcing the V2 value length limit.
func (p *Packet) AddAttr(typ byte, value []byte) error {
	if len(value) > MaxAttrValueLen {
		return fmt.Errorf("portal: attribute 0x%02x value too long: %d", typ, len(value))
	}
	p.Attributes = append(p.Attributes, AVP{Type: typ, Value: append([]byte(nil), value...)})
	p.AttrNum = byte(len(p.Attributes))
	return nil
}

// AddStringAttr appends a string attribute.
func (p *Packet) AddStringAttr(typ byte, value string) error {
	return p.AddAttr(typ, []byte(value))
}

// GetAttr returns the first attribute of the given type.
func (p *Packet) GetAttr(typ byte) ([]byte, bool) {
	for _, a := range p.Attributes {
		if a.Type == typ {
			return a.Value, true
		}
	}
	return nil, false
}

// GetStringAttr returns the first attribute of the given type as a string.
func (p *Packet) GetStringAttr(typ byte) string {
	value, _ := p.GetAttr(typ)
	return string(value)
}

// Parse decodes a Portal V2 packet. The 16-byte fixed header is followed
// immediately by AttrNum TLV attributes. Portal has no packet Authenticator.
func Parse(data []byte) (*Packet, error) {
	if len(data) < HeaderLen {
		return nil, fmt.Errorf("portal: packet too short: %d", len(data))
	}
	if len(data) > MaxPacketLen {
		return nil, fmt.Errorf("portal: packet too long: %d", len(data))
	}
	if data[0] != VersionV1 {
		return nil, fmt.Errorf("portal: unsupported wire version 0x%02x", data[0])
	}
	if data[3] != 0 {
		return nil, fmt.Errorf("portal: reserved header byte must be zero: 0x%02x", data[3])
	}
	p := &Packet{Header: Header{
		Version:  data[0],
		Type:     MessageType(data[1]),
		AuthType: data[2],
		Reserved: data[3],
		SerialNo: binary.BigEndian.Uint16(data[4:6]),
		ReqID:    binary.BigEndian.Uint16(data[6:8]),
		UserIP:   net.IPv4(data[8], data[9], data[10], data[11]),
		UserPort: binary.BigEndian.Uint16(data[12:14]),
		ErrCode:  data[14],
		AttrNum:  data[15],
	}}
	pos := HeaderLen
	for i := 0; i < int(p.AttrNum); i++ {
		if pos+2 > len(data) {
			return nil, fmt.Errorf("portal: truncated attribute header at %d", pos)
		}
		attrType := data[pos]
		attrLen := int(data[pos+1])
		if attrLen < 2 || pos+attrLen > len(data) {
			return nil, fmt.Errorf("portal: invalid attribute length %d at %d", attrLen, pos)
		}
		p.Attributes = append(p.Attributes, AVP{
			Type:  attrType,
			Value: append([]byte(nil), data[pos+2:pos+attrLen]...),
		})
		pos += attrLen
	}
	if pos != len(data) {
		return nil, fmt.Errorf("portal: trailing bytes after attributes: %d", len(data)-pos)
	}
	return p, nil
}

// Encode serializes a Portal V2 packet using the 16-byte fixed header and
// TLV attributes. It does not calculate or append a packet-level authenticator.
func (p *Packet) Encode() ([]byte, error) {
	if p.Version != VersionV1 {
		return nil, fmt.Errorf("portal: unsupported wire version 0x%02x", p.Version)
	}
	if p.Reserved != 0 {
		return nil, fmt.Errorf("portal: reserved header byte must be zero: 0x%02x", p.Reserved)
	}
	if p.UserIP.To4() == nil {
		return nil, errors.New("portal: user IP must be IPv4")
	}
	if len(p.Attributes) > 255 {
		return nil, fmt.Errorf("portal: too many attributes: %d", len(p.Attributes))
	}
	buf := bytes.NewBuffer(make([]byte, 0, HeaderLen+len(p.Attributes)*8))
	head := make([]byte, HeaderLen)
	head[0] = p.Version
	head[1] = byte(p.Type)
	head[2] = p.AuthType
	head[3] = p.Reserved
	binary.BigEndian.PutUint16(head[4:6], p.SerialNo)
	binary.BigEndian.PutUint16(head[6:8], p.ReqID)
	if ip := p.UserIP.To4(); ip != nil {
		copy(head[8:12], ip)
	}
	binary.BigEndian.PutUint16(head[12:14], p.UserPort)
	head[14] = p.ErrCode
	head[15] = byte(len(p.Attributes))
	buf.Write(head)
	for _, a := range p.Attributes {
		if len(a.Value) > MaxAttrValueLen {
			return nil, fmt.Errorf("portal: attribute 0x%02x value too long: %d", a.Type, len(a.Value))
		}
		buf.WriteByte(a.Type)
		buf.WriteByte(byte(len(a.Value) + 2))
		buf.Write(a.Value)
	}
	if buf.Len() > MaxPacketLen {
		return nil, fmt.Errorf("portal: encoded packet too long: %d", buf.Len())
	}
	p.AttrNum = byte(len(p.Attributes))
	return buf.Bytes(), nil
}

|| password || challenge), chapID = low byte of ReqID
//
// Password is used as-is (no zero padding); the challenge comes from
// ACK_CHALLENGE and must be exactly 16 bytes.
func ChapPassword(chapID byte, password string, challenge []byte) ([16]byte, error) {
	var out [16]byte
	if len(challenge) != 16 {
		return out, errors.New("portal: challenge must be 16 bytes")
	}
	h := md5.New() //nolint:gosec // protocol requirement
	h.Write([]byte{chapID})
	h.Write([]byte(password))
	h.Write(challenge)
	copy(out[:], h.Sum(nil))
	return out, nil
}

// ChapID returns the CHAP identifier carried in a Portal ReqID.
func ChapID(reqID uint16) byte {
	return byte(reqID & 0xff)
}

// MacAddress extracts the terminal MAC from AttrUserMac (0x0b).
// Six-byte binary values and common textual formats are normalized to
// upper-case colon notation. An empty string means the attribute is absent
// or does not contain a valid MAC address.
func (p *Packet) MacAddress() string {
	raw, ok := p.GetAttr(AttrUserMac)
	if !ok || len(raw) == 0 {
		return ""
	}
	if len(raw) == 6 {
		return fmt.Sprintf("%02X:%02X:%02X:%02X:%02X:%02X",
			raw[0], raw[1], raw[2], raw[3], raw[4], raw[5])
	}
	return NormalizeMACAddress(string(raw))
}

// NormalizeMACAddress returns a MAC address in upper-case colon notation.
// It delegates to the shared MAC normalization helper used by RADIUS policy.
func NormalizeMACAddress(raw string) string {
	return common.NormalizeMACAddress(raw)
}

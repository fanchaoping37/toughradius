package portal

import (
	"encoding/binary"
	"fmt"
	"net"
)

// Notification is a decoded NAS-initiated Portal V2 event. Timestamp and
// Session-Time values are exposed as raw 32-bit wire values: the supplied
// captures establish their widths and byte order, but not every field's
// epoch, unit, or rollover semantics.
type Notification struct {
	Type      MessageType
	NASAddr   string
	Version   byte
	AuthType  byte
	SerialNo  uint16
	ReqID     uint16
	UserIP    string
	UserPort  uint16
	ErrCode   byte

	SessionID  string
	BASIP      string
	Username   string
	NASID      string
	NASPortID  string
	HTTPUserAgent string
	TextInfo   string

	SessionStartTimeRaw uint32
	SessionStopTimeRaw  uint32
	SessionTimeRaw      uint32
	InputOctets         uint32
	OutputOctets        uint32
	InputPackets        uint32
	OutputPackets       uint32
	InputGigawords      uint32
	OutputGigawords     uint32
}

// ParseNotification decodes one of the NAS-originated Portal V2 notifications
// confirmed by captures: NTF_LOGOUT (8), NTF_USER_HEARTBEAT (14),
// NTF_MACUSER_LOGON (50), or NTF_MACUSER_LOGOUT (52).
func ParseNotification(packet *Packet, nasAddr string) (Notification, error) {
	if packet == nil {
		return Notification{}, fmt.Errorf("portal: nil notification packet")
	}
	switch packet.Type {
	case TypeNtfLogout, TypeNtfUserHeartbeat, TypeNtfMacUserLogon, TypeNtfMacUserLogout:
	default:
		return Notification{}, fmt.Errorf("portal: type %s is not a confirmed notification", packet.Type)
	}
	if packet.UserIP.To4() == nil {
		return Notification{}, fmt.Errorf("portal: notification user IP is not IPv4")
	}
	n := Notification{
		Type:      packet.Type,
		NASAddr:   nasAddr,
		Version:   packet.Version,
		AuthType:  packet.AuthType,
		SerialNo:  packet.SerialNo,
		ReqID:     packet.ReqID,
		UserIP:    packet.UserIP.To4().String(),
		UserPort:  packet.UserPort,
		ErrCode:   packet.ErrCode,
		BASIP:     portalAttrIPv4(packet, AttrBasIP),
		Username:  packet.GetStringAttr(AttrUserName),
		NASID:     packet.GetStringAttr(AttrNASID),
		NASPortID: packet.GetStringAttr(AttrNASPortID),
		HTTPUserAgent: packet.GetStringAttr(AttrHTTPUserAgent),
		TextInfo:  packet.GetStringAttr(AttrTextInfo),
	}
	if mac := packet.MacAddress(); mac != "" {
		n.SessionID = mac
	} else {
		n.SessionID = packet.GetStringAttr(AttrUserMac)
	}

	fields := []struct {
		typ  byte
		name string
		dst  *uint32
	}{
		{AttrSessionStartTime, "Session-Start-Time", &n.SessionStartTimeRaw},
		{AttrSessionStopTime, "Session-Stop-Time", &n.SessionStopTimeRaw},
		{AttrSessionTime, "Session-Time", &n.SessionTimeRaw},
		{AttrAcctInputOctets, "Acct-INPUT-Octets", &n.InputOctets},
		{AttrAcctOutputOctets, "Acct-OUTPUT-Octets", &n.OutputOctets},
		{AttrAcctInputPackets, "Acct-INPUT-Packets", &n.InputPackets},
		{AttrAcctOutputPackets, "Acct-OUTPUT-Packets", &n.OutputPackets},
		{AttrAcctInputGigawords, "Acct-INPUT-GigaWords", &n.InputGigawords},
		{AttrAcctOutputGigawords, "Acct-OUTPUT-GigaWords", &n.OutputGigawords},
	}
	for _, field := range fields {
		value, ok := packet.GetAttr(field.typ)
		if !ok {
			continue
		}
		if len(value) != 4 {
			return Notification{}, fmt.Errorf("portal: %s must be 4 bytes, got %d", field.name, len(value))
		}
		*field.dst = binary.BigEndian.Uint32(value)
	}

	// The capture-backed attribute layout is message-specific. Do not infer
	// required fields for other NAS models from this single profile.
	if packet.Type == TypeNtfMacUserLogon || packet.Type == TypeNtfMacUserLogout {
		if value, ok := packet.GetAttr(AttrUserMac); ok && len(value) != 6 {
			if _, err := net.ParseMAC(string(value)); err != nil {
				return Notification{}, fmt.Errorf("portal: Session-ID/MAC has invalid length %d", len(value))
			}
		}
	}
	return n, nil
}

// TotalInputBytes combines the 32-bit octet counter with its Gigawords
// extension without losing rollover information.
func (n Notification) TotalInputBytes() uint64 {
	return uint64(n.InputGigawords)<<32 | uint64(n.InputOctets)
}

// TotalOutputBytes combines the 32-bit octet counter with its Gigawords
// extension without losing rollover information.
func (n Notification) TotalOutputBytes() uint64 {
	return uint64(n.OutputGigawords)<<32 | uint64(n.OutputOctets)
}

package portal

import (
	"encoding/hex"
	"net"
	"testing"
)

func TestParseCapturedPortalNotifications(t *testing.T) {
	tests := []struct {
		name string
		wire string
		typ  MessageType
		check func(*testing.T, Notification)
	}{
		{
			name: "NTF_LOGOUT",
			wire: "01080000048c6e4f0adc394000000001050e557365722072657175657374",
			typ: TypeNtfLogout,
			check: func(t *testing.T, n Notification) {
				if n.UserIP != "10.220.57.64" || n.TextInfo != "User request" {
					t.Fatalf("unexpected logout notification: %+v", n)
				}
			},
		},
		{
			name: "NTF_USER_HEARTBEAT",
			wire: "010e000078d368740adc3d0f00000001050e557365722072657175657374",
			typ: TypeNtfUserHeartbeat,
			check: func(t *testing.T, n Notification) {
				if n.UserIP != "10.220.61.15" || n.TextInfo != "User request" {
					t.Fatalf("unexpected heartbeat notification: %+v", n)
				}
			},
		},
		{
			name: "NTF_MACUSER_LOGON",
			wire: "01320000f41600000a6e001a000000070b087c67a2c28cab0a06ac0a03190105313233300c53582d515a592d6261735012303030303031303030303033353237310663ee1f6734164d6963726f4d657373656e676572436c69656e74",
			typ: TypeNtfMacUserLogon,
			check: func(t *testing.T, n Notification) {
				if n.UserIP != "10.110.0.26" || n.SessionID != "7C:67:A2:C2:8C:AB" ||
					n.BASIP != "172.10.3.25" || n.Username != "123" ||
					n.NASID != "SX-QZY-bas" || n.NASPortID != "0000001000003527" ||
					n.HTTPUserAgent != "MicroMessengerClient" || n.SessionStartTimeRaw != 0x63ee1f67 {
					t.Fatalf("unexpected MAC logon notification: %+v", n)
				}
			},
		},
		{
			name: "NTF_MACUSER_LOGOUT",
			wire: "0134000026ce00000a6e001a0000000c0b087c67a2c28cab0a06ac0a03190105313233300c53582d515a592d626173320663ee1f793306028bbe1235060002e1ba3606000e34803706000002e23806000004ba3906000000003a0600000000",
			typ: TypeNtfMacUserLogout,
			check: func(t *testing.T, n Notification) {
				if n.UserIP != "10.110.0.26" || n.SessionID != "7C:67:A2:C2:8C:AB" ||
					n.Username != "123" || n.SessionStopTimeRaw != 0x63ee1f79 ||
					n.SessionTimeRaw != 0x028bbe12 || n.InputOctets != 0x0002e1ba ||
					n.OutputOctets != 0x000e3480 || n.InputPackets != 0x000002e2 ||
					n.OutputPackets != 0x000004ba || n.InputGigawords != 0 ||
					n.OutputGigawords != 0 {
					t.Fatalf("unexpected MAC logout notification: %+v", n)
				}
				if n.TotalInputBytes() != 188858 || n.TotalOutputBytes() != 930944 {
					t.Fatalf("unexpected 64-bit counters: input=%d output=%d", n.TotalInputBytes(), n.TotalOutputBytes())
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := hex.DecodeString(tt.wire)
			if err != nil {
				t.Fatal(err)
			}
			packet, err := Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			if packet.Type != tt.typ {
				t.Fatalf("type = %s, want %s", packet.Type, tt.typ)
			}
			got, err := ParseNotification(packet, "192.0.2.1:2000")
			if err != nil {
				t.Fatal(err)
			}
			tt.check(t, got)
		})
	}
}

func TestParseNotificationRejectsMalformedCounter(t *testing.T) {
	packet := NewPacket(TypeNtfMacUserLogout, AuthChap, 1, 0, net.ParseIP("10.0.0.1"), 0)
	if err := packet.AddAttr(AttrAcctInputOctets, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseNotification(packet, "192.0.2.1:2000"); err == nil {
		t.Fatal("expected malformed 32-bit counter to be rejected")
	}
}

package portal

import (
	"bytes"
	"crypto/md5" //nolint:gosec // test verifies the Portal CHAP calculation
	"encoding/hex"
	"net"
	"testing"
)

func testChallenge() []byte {
	return []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08,
		0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10}
}

func TestPortalV2UsesSixteenByteHeader(t *testing.T) {
	p := NewPacket(TypeReqAuth, AuthChap, 0x1234, 0x5678, net.ParseIP("10.0.0.1"), 0)
	if err := p.AddStringAttr(AttrUserName, "alice"); err != nil {
		t.Fatal(err)
	}
	chap, err := ChapPassword(ChapID(p.ReqID), "secret123", testChallenge())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.AddAttr(AttrChapPassword, chap[:]); err != nil {
		t.Fatal(err)
	}

	wire, err := p.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if len(wire) != HeaderLen+2+len("alice")+2+16 {
		t.Fatalf("wire length = %d", len(wire))
	}
	if len(wire) < HeaderLen || wire[0] != VersionV1 || wire[1] != byte(TypeReqAuth) {
		t.Fatalf("unexpected fixed header: %x", wire[:HeaderLen])
	}
	if wire[15] != 2 {
		t.Fatalf("AttrNum = %d, want 2", wire[15])
	}
	if wire[16] != AttrUserName {
		t.Fatalf("first TLV starts at offset 16 with type 0x%02x", wire[16])
	}

	got, err := Parse(wire)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != VersionV1 || got.Type != TypeReqAuth || got.AuthType != AuthChap ||
		got.SerialNo != 0x1234 || got.ReqID != 0x5678 || got.ErrCode != 0 ||
		!got.UserIP.Equal(net.ParseIP("10.0.0.1")) {
		t.Errorf("header mismatch: %+v", got.Header)
	}
	if got.GetStringAttr(AttrUserName) != "alice" {
		t.Errorf("username = %q", got.GetStringAttr(AttrUserName))
	}
	gotChap, ok := got.GetAttr(AttrChapPassword)
	if !ok || !bytes.Equal(gotChap, chap[:]) {
		t.Errorf("CHAP password mismatch: %x", gotChap)
	}
}

func TestParseCapturedType48Hex(t *testing.T) {
	raw, err := hex.DecodeString("013000007eb900000adc0115000000030b0822f92487e3d80a06ac0a0319300c53582d515a592d626173")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != VersionV1 || p.Type != TypeReqMacBindingInfo {
		t.Fatalf("unexpected version/type: %d/%s", p.Version, p.Type)
	}
	if p.SerialNo != 0x7eb9 || p.ReqID != 0 || p.UserIP.String() != "10.220.1.21" ||
		p.UserPort != 0 || p.ErrCode != 0 || p.AttrNum != 3 {
		t.Fatalf("captured header decoded incorrectly: %+v", p.Header)
	}
	if got := p.MacAddress(); got != "22:F9:24:87:E3:D8" {
		t.Fatalf("MAC = %q", got)
	}
	if got, _ := p.GetAttr(AttrBasIP); !bytes.Equal(got, []byte{172, 10, 3, 25}) {
		t.Fatalf("BAS-IP bytes = %v", got)
	}
	if got := p.GetStringAttr(AttrNASID); got != "SX-QZY-bas" {
		t.Fatalf("NAS-ID = %q", got)
	}

	resp := NewPacket(TypeAckMacBindingInfo, p.AuthType, p.SerialNo, p.ReqID, p.UserIP, ErrReject)
	resp.UserPort = p.UserPort
	if err := resp.AddAttr(AttrUserMac, mustAttr(t, p, AttrUserMac)); err != nil {
		t.Fatal(err)
	}
	if err := resp.AddAttr(AttrBasIP, mustAttr(t, p, AttrBasIP)); err != nil {
		t.Fatal(err)
	}
	if err := resp.AddStringAttr(AttrNASID, p.GetStringAttr(AttrNASID)); err != nil {
		t.Fatal(err)
	}
	wire, err := resp.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if len(wire) < HeaderLen || wire[0] != VersionV1 || wire[1] != byte(TypeAckMacBindingInfo) {
		t.Fatalf("Type 49 response does not use the 16-byte header: %x", wire)
	}
	parsed, err := Parse(wire)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Type != TypeAckMacBindingInfo || parsed.ErrCode != ErrReject ||
		parsed.MacAddress() != "22:F9:24:87:E3:D8" || parsed.GetStringAttr(AttrNASID) != "SX-QZY-bas" {
		t.Fatalf("Type 49 response mismatch: %+v", parsed)
	}
}

func TestParseCapturedType49FailureHex(t *testing.T) {
	raw, err := hex.DecodeString("01310000aba700000a6e001a000001030b087c67a2c28cab0a06ac0a0319300c53582d515a592d626173")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != VersionV1 || p.Type != TypeAckMacBindingInfo || p.SerialNo != 0xaba7 ||
		p.UserIP.String() != "10.110.0.26" || p.ErrCode != ErrReject || p.AttrNum != 3 {
		t.Fatalf("captured Type 49 header mismatch: %+v", p.Header)
	}
	if p.MacAddress() != "7C:67:A2:C2:8C:AB" ||
		!bytes.Equal(mustAttr(t, p, AttrBasIP), []byte{172, 10, 3, 25}) ||
		p.GetStringAttr(AttrNASID) != "SX-QZY-bas" {
		t.Fatalf("captured Type 49 context attributes mismatch: %+v", p.Attributes)
	}
}

func TestChapPasswordVector(t *testing.T) {
	h := md5.New() //nolint:gosec // test vector for CHAP, not packet authentication
	h.Write([]byte{0x78})
	h.Write([]byte("campuspwd"))
	h.Write(testChallenge())
	want := h.Sum(nil)
	got, err := ChapPassword(0x78, "campuspwd", testChallenge())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got[:], want) {
		t.Errorf("CHAP password = %x, want %x", got, want)
	}
	if ChapID(0x1278) != 0x78 {
		t.Error("ChapID must use the low byte of ReqID")
	}
	if _, err := ChapPassword(1, "pwd", []byte("short")); err == nil {
		t.Error("expected error for short challenge")
	}
}

func TestParseRejectsMalformedPackets(t *testing.T) {
	valid := NewPacket(TypeReqChallenge, AuthChap, 1, 0, net.ParseIP("1.2.3.4"), 0)
	if err := valid.AddStringAttr(AttrUserName, "alice"); err != nil {
		t.Fatal(err)
	}
	wire, err := valid.Encode()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		data []byte
	}{
		{"short", wire[:10]},
		{"wrong version", append([]byte{0x03}, wire[1:]...)},
		{"nonzero reserved", append(append([]byte(nil), wire[:3]...), append([]byte{1}, wire[4:]...)...)},
		{"truncated attribute header", wire[:HeaderLen+1]},
		{"bad attribute length", func() []byte {
			b := append([]byte(nil), wire...)
			b[HeaderLen+1] = 1
			return b
		}()},
		{"trailing bytes", append(append([]byte(nil), wire...), 0x00)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Parse(tt.data); err == nil {
				t.Error("expected parse error")
			}
		})
	}
}

func TestNormalizeMACAddress(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"22:f9:24:87:e3:d8", "22:F9:24:87:E3:D8"},
		{"22-F9-24-87-E3-D8", "22:F9:24:87:E3:D8"},
		{"22f92487e3d8", "22:F9:24:87:E3:D8"},
		{"22f9.2487.e3d8", "22:F9:24:87:E3:D8"},
		{"invalid", ""},
		{"22:f9:24:87:e3", ""},
	}
	for _, tt := range tests {
		if got := NormalizeMACAddress(tt.input); got != tt.want {
			t.Errorf("NormalizeMACAddress(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func mustAttr(t *testing.T, p *Packet, typ byte) []byte {
	t.Helper()
	value, ok := p.GetAttr(typ)
	if !ok {
		t.Fatalf("attribute 0x%02x missing", typ)
	}
	return value
}

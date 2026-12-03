package portal

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"gorm.io/gorm"
)

func newMACBindingTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.RadiusUser{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestLookupRadiusUserMACBinding(t *testing.T) {
	db := newMACBindingTestDB(t)
	if err := db.Create(&domain.RadiusUser{
		Username: "22aff7a047ae", MacAddr: "22-AF-F7-A0-47-AE", BindMac: 1, Status: "enabled",
	}).Error; err != nil {
		t.Fatal(err)
	}

	got, err := LookupRadiusUserMACBinding(db, "22:af:f7:a0:47:ae")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Matched || got.Username != "22aff7a047ae" {
		t.Fatalf("lookup result = %+v, want unique enabled RADIUS user", got)
	}

	got, err = LookupRadiusUserMACBinding(db, "22:af:f7:a0:47:ff")
	if err != nil {
		t.Fatal(err)
	}
	if got.Matched {
		t.Fatalf("unbound MAC unexpectedly matched: %+v", got)
	}

	got, err = LookupRadiusUserMACBinding(db, "not-a-mac")
	if err != nil {
		t.Fatal(err)
	}
	if got.Matched {
		t.Fatalf("invalid MAC unexpectedly matched: %+v", got)
	}
}

func TestLookupRadiusUserMACBindingFailsClosedOnDuplicate(t *testing.T) {
	db := newMACBindingTestDB(t)
	for _, username := range []string{"user-a", "user-b"} {
		if err := db.Create(&domain.RadiusUser{
			Username: username, MacAddr: "22:f9:24:87:e3:d8", BindMac: 1, Status: "enabled",
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	got, err := LookupRadiusUserMACBinding(db, "22f92487e3d8")
	if err != nil {
		t.Fatal(err)
	}
	if got.Matched {
		t.Fatalf("duplicate MAC binding must fail closed: %+v", got)
	}
}

func TestLookupRadiusUserMACBindingIgnoresDisabledUser(t *testing.T) {
	db := newMACBindingTestDB(t)
	if err := db.Create(&domain.RadiusUser{
		Username: "disabled-user", MacAddr: "22:f9:24:87:e3:d8", BindMac: 1, Status: "disabled",
	}).Error; err != nil {
		t.Fatal(err)
	}
	got, err := LookupRadiusUserMACBinding(db, "22:f9:24:87:e3:d8")
	if err != nil {
		t.Fatal(err)
	}
	if got.Matched {
		t.Fatalf("disabled user unexpectedly matched: %+v", got)
	}
}


func TestLookupRadiusUserMACBindingRequiresRADIUSBindFlag(t *testing.T) {
	db := newMACBindingTestDB(t)
	if err := db.Create(&domain.RadiusUser{
		Username: "unbound-user", MacAddr: "22:f9:24:87:e3:d8", BindMac: 0, Status: "enabled",
	}).Error; err != nil {
		t.Fatal(err)
	}
	got, err := LookupRadiusUserMACBinding(db, "22:f9:24:87:e3:d8")
	if err != nil {
		t.Fatal(err)
	}
	if got.Matched {
		t.Fatalf("user without RADIUS BindMac enabled unexpectedly matched: %+v", got)
	}
}

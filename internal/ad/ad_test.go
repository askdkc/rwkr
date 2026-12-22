package ad

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-ldap/ldap/v3"
)

func TestConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("AD_SERVER_IP=192.0.2.10\nAD_ADMIN_PASSWORD='a$word # space !'\nAD_TLS_SERVER_NAME=dc.test.example\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil || cfg.address != "192.0.2.10:636" || cfg.tlsConfig.ServerName != "dc.test.example" || cfg.tlsConfig.InsecureSkipVerify || cfg.password != "a$word # space !" {
		t.Fatalf("LDAPS configuration failed: %v", err)
	}
	for _, data := range []string{"AD_SERVER_IP=192.0.2.10", "AD_ADMIN_PASSWORD=hidden", "AD_SERVER_IP=ldap://example\nAD_ADMIN_PASSWORD=hidden", "AD_SERVER_IP=192.0.2.10\nAD_ADMIN_PASSWORD='hidden"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil || strings.Contains(err.Error(), "hidden") {
			t.Error("bad config accepted or leaked")
		}
	}
}

func TestUserFilter(t *testing.T) {
	f := userFilter("x*)(admin=*)", "CN=Staff (West),DC=test")
	if strings.Contains(f, "(admin=") || !strings.Contains(f, `x\2a\29\28admin=\2a\29`) || !strings.Contains(f, `Staff \28West\29`) {
		t.Fatal(f)
	}
	if !strings.Contains(userFilter("student@example.org", ""), "(userPrincipalName=") {
		t.Fatal("missing UPN")
	}
}

func TestAuthFailuresAreGeneric(t *testing.T) {
	d := &Directory{}
	for _, s := range []string{"", "   ", "admin\x00"} {
		if _, err := d.Authenticate(context.Background(), s, "password"); !errors.Is(err, ErrDenied) {
			t.Fatal("invalid user accepted")
		}
	}
	if _, err := d.Authenticate(context.Background(), "name", ""); !errors.Is(err, ErrDenied) {
		t.Fatal("empty bind")
	}
	if !errors.Is(userBindError(ldap.NewError(49, errors.New("private"))), ErrDenied) {
		t.Fatal("invalid credentials")
	}
	if err := userBindError(errors.New("private")); err == nil || strings.Contains(err.Error(), "private") || errors.Is(err, ErrDenied) {
		t.Fatal("network errors")
	}
}

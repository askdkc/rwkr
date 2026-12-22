package ad

import (
	"context"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ber "github.com/go-asn1-ber/asn1-ber"
	"github.com/go-ldap/ldap/v3"
)

// Only a loopback TLS fixture. Handles the subset of LDAP used by the portal.
const testBase = "DC=lab,DC=example"
const testDN = "CN=Aya," + testBase
const testGUID = "\x33\x22\x11\x00\x55\x44\x77\x66\x88\x99\xaa\xbb\xcc\xdd\xee\xff"

func fixture(t *testing.T) string {
	t.Helper()
	certServer := httptest.NewTLSServer(nil)
	defer certServer.Close()
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: certServer.TLS.Certificates, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveLDAP(conn)
		}
	}()
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certServer.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".env")
	data := fmt.Sprintf("AD_SERVER_IP=127.0.0.1\nAD_PORT=%d\nAD_ADMIN_PASSWORD='service-only'\nAD_CA_FILE='%s'\n", listener.Addr().(*net.TCPAddr).Port, ca)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func octet(v string) *ber.Packet {
	return ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, v, "")
}

func entry(dn string, attrs map[string]string) *ber.Packet {
	packet := ber.Encode(ber.ClassApplication, ber.TypeConstructed, ldap.ApplicationSearchResultEntry, nil, "")
	packet.AppendChild(octet(dn))
	list := ber.NewSequence("")
	for key, v := range attrs {
		a := ber.NewSequence("")
		a.AppendChild(octet(key))
		set := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSet, nil, "")
		set.AppendChild(octet(v))
		a.AppendChild(set)
		list.AppendChild(a)
	}
	packet.AppendChild(list)
	return packet
}

func result(tag ber.Tag, code int) *ber.Packet {
	p := ber.Encode(ber.ClassApplication, ber.TypeConstructed, tag, nil, "")
	p.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagEnumerated, code, ""))
	p.AppendChild(octet(""))
	p.AppendChild(octet(""))
	return p
}

func serveLDAP(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(12 * time.Second))
	identity := ""
	for {
		p, err := ber.ReadPacket(c)
		if err != nil || len(p.Children) < 2 {
			return
		}
		send := func(value *ber.Packet) {
			out := ber.NewSequence("")
			out.AppendChild(p.Children[0])
			out.AppendChild(value)
			c.Write(out.Bytes())
		}
		req := p.Children[1]
		switch req.Tag {
		case ldap.ApplicationBindRequest:
			if len(req.Children) < 3 {
				return
			}
			dn, pw := req.Children[1].Data.String(), req.Children[2].Data.String()
			if identity != "" {
				return
			} // force a separate socket for the interactive bind
			if (dn == "Administrator@lab.example" && pw == "service-only") || (dn == testDN && pw == "fixture-only") {
				identity = dn
				send(result(ldap.ApplicationBindResponse, 0))
			} else {
				send(result(ldap.ApplicationBindResponse, 49))
			}
		case ldap.ApplicationSearchRequest:
			if len(req.Children) < 7 {
				return
			}
			base := req.Children[0].Data.String()
			switch {
			case base == "":
				send(entry("", map[string]string{"defaultNamingContext": testBase}))
			case base == testDN && identity == testDN:
				send(entry(testDN, map[string]string{"objectGUID": testGUID}))
			case identity != "Administrator@lab.example" || base != testBase:
				send(result(ldap.ApplicationSearchResultDone, 50))
				continue
			case req.Children[1].Value == int64(ldap.ScopeBaseObject):
				send(entry(testBase, map[string]string{"objectClass": "domain"}))
			default:
				filter, _ := ldap.DecompileFilter(req.Children[6])
				if strings.Contains(filter, "(sAMAccountName=aya)") || strings.Contains(filter, "(userPrincipalName=aya@lab.example)") {
					send(entry(testDN, map[string]string{"objectGUID": testGUID, "sAMAccountName": "aya", "displayName": "山田 あや", "userPrincipalName": "aya@lab.example"}))
				}
			}
			send(result(ldap.ApplicationSearchResultDone, 0))
		default:
			return
		}
	}
}

func TestLDAPS(t *testing.T) {
	cfg, err := Load(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	d, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"aya", "aya@lab.example"} {
		u, err := d.Authenticate(ctx, name, "fixture-only")
		if err != nil || u.Name != "山田 あや" || u.GUID != "00112233-4455-6677-8899-aabbccddeeff" {
			t.Fatal("unexpected user", u, err)
		}
	}
	for _, pair := range [][2]string{{"aya", "bad"}, {"someone", "fixture-only"}} {
		if _, err := d.Authenticate(ctx, pair[0], pair[1]); !errors.Is(err, ErrDenied) {
			t.Fatal("bad login accepted", err)
		}
	}
	cfg.password = "wrong"
	if _, err := Open(ctx, cfg); !errors.Is(err, errService) {
		t.Fatal("bad service account accepted", err)
	}
	cfg.tlsConfig = cfg.tlsConfig.Clone()
	cfg.tlsConfig.ServerName = "other.example.invalid"
	if _, err := Open(ctx, cfg); err == nil || !strings.Contains(err.Error(), "証明書") {
		t.Fatal("wrong certificate accepted", err)
	}
}

func TestRejectedServicePasswordStopsRebind(t *testing.T) {
	cfg, err := Load(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.bindUser = "Administrator@lab.example"
	cfg.baseDN = testBase
	d, err := Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	d.cfg.password = "wrong"
	if _, err := d.Authenticate(context.Background(), "aya", "fixture-only"); !errors.Is(err, errService) {
		t.Fatal("expected service failure")
	}
	d.cfg.password = cfg.password
	if _, err := d.Authenticate(context.Background(), "aya", "fixture-only"); !errors.Is(err, errService) {
		t.Fatal("retried rejected service password")
	}
}

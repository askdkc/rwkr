package ad

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/go-ldap/ldap/v3"
)

var ErrDenied = errors.New("authentication denied")
var errSearch = errors.New("ADの検索に失敗しました。検索基点と読取権限を確認してください")
var errService = errors.New("検索アカウントの認証を拒否されました。設定を確認して再起動してください")

type User struct {
	GUID string `json:"-"`
	Name string `json:"displayName"`
}

type Directory struct {
	cfg Config
	// Serialize service binds. Stop on a rejected password to avoid repeated lockouts.
	mu      sync.Mutex
	stopped bool
}

func (c Config) dial(ctx context.Context) (*ldap.Conn, error) {
	dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: c.tlsConfig}
	conn, err := dialer.DialContext(ctx, "tcp", c.address)
	if err != nil {
		var certErr *tls.CertificateVerificationError
		if errors.As(err, &certErr) {
			return nil, errors.New("LDAPS証明書を検証できません。AD_TLS_SERVER_NAME、AD_CA_FILE と有効期限を確認してください")
		}
		return nil, errors.New("LDAPSに接続できません。IP、ポート、TLS設定を確認してください")
	}
	deadline := time.Now().Add(8 * time.Second)
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	if err := conn.SetDeadline(deadline); err != nil {
		conn.Close()
		return nil, errSearch
	}
	l := ldap.NewConn(conn, true)
	l.SetTimeout(5 * time.Second)
	l.Start()
	return l, nil
}

func baseSearch(l *ldap.Conn, base, attribute string) (string, error) {
	req := ldap.NewSearchRequest(base, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 5, false, "(objectClass=*)", []string{attribute}, nil)
	result, err := l.Search(req)
	if err != nil || len(result.Entries) != 1 {
		return "", errSearch
	}
	value := result.Entries[0].GetEqualFoldAttributeValue(attribute)
	if value == "" {
		return "", errSearch
	}
	return value, nil
}

// Open verifies the service account before accepting any HTTP login.
func Open(ctx context.Context, c Config) (*Directory, error) {
	l, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer l.Close()
	if c.bindUser != "" {
		if err := l.Bind(c.bindUser, c.password); err != nil {
			return nil, serviceError(err)
		}
	}
	if c.baseDN == "" || c.bindUser == "" {
		naming, err := baseSearch(l, "", "defaultNamingContext")
		if err != nil {
			return nil, errors.New("RootDSE の取得失敗。AD_BIND_USER と AD_BASE_DN を指定してください")
		}
		if c.baseDN == "" {
			c.baseDN = naming
		}
		if c.bindUser == "" {
			domain, err := domainFromDN(naming)
			if err != nil {
				return nil, err
			}
			c.bindUser = "Administrator@" + domain
			if err := l.Bind(c.bindUser, c.password); err != nil {
				return nil, serviceError(err)
			}
		}
	}
	if _, err := baseSearch(l, c.baseDN, "objectClass"); err != nil {
		return nil, err
	}
	return &Directory{cfg: c}, nil
}

func domainFromDN(naming string) (string, error) {
	dn, err := ldap.ParseDN(naming)
	bad := errors.New("AD_BIND_USER をUPNまたはDNで指定してください")
	if err != nil || len(dn.RDNs) == 0 {
		return "", bad
	}
	var labels []string
	for _, rdn := range dn.RDNs {
		if len(rdn.Attributes) != 1 || !strings.EqualFold(rdn.Attributes[0].Type, "dc") || rdn.Attributes[0].Value == "" {
			return "", bad
		}
		labels = append(labels, rdn.Attributes[0].Value)
	}
	return strings.Join(labels, "."), nil
}

func serviceError(err error) error {
	if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
		return errService
	}
	return errors.New("LDAPS検索用バインドに失敗しました")
}

func (d *Directory) searchConnection(ctx context.Context) (*ldap.Conn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return nil, errService
	}
	l, err := d.cfg.dial(ctx)
	if err != nil {
		return nil, err
	}
	if err := l.Bind(d.cfg.bindUser, d.cfg.password); err != nil {
		l.Close()
		reason := serviceError(err)
		d.stopped = errors.Is(reason, errService)
		return nil, reason
	}
	return l, nil
}

func userFilter(name, group string) string {
	attr := "sAMAccountName"
	if strings.Contains(name, "@") {
		attr = "userPrincipalName"
	}
	filter := "(&(objectCategory=person)(objectClass=user)(!(userAccountControl:1.2.840.113556.1.4.803:=2))(" + attr + "=" + ldap.EscapeFilter(name) + ")"
	if group != "" {
		filter += "(memberOf=" + ldap.EscapeFilter(group) + ")"
	}
	return filter + ")"
}

func (d *Directory) find(ctx context.Context, name string) (*ldap.Entry, error) {
	l, err := d.searchConnection(ctx)
	if err != nil {
		return nil, err
	}
	defer l.Close()
	req := ldap.NewSearchRequest(
		d.cfg.baseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 2, 5, false,
		userFilter(name, d.cfg.groupDN),
		[]string{"objectGUID", "displayName", "sAMAccountName", "userPrincipalName"}, nil,
	)
	result, err := l.Search(req)
	if ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded) {
		return nil, ErrDenied
	}
	if err != nil {
		return nil, errSearch
	}
	if len(result.Entries) != 1 || result.Entries[0].DN == "" {
		return nil, ErrDenied
	}
	return result.Entries[0], nil
}

func userBindError(err error) error {
	if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
		return ErrDenied
	}
	return errors.New("利用者のLDAPS認証を完了できませんでした")
}

func (d *Directory) Authenticate(ctx context.Context, name, password string) (User, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 256 || password == "" || len(password) > 1024 || strings.ContainsAny(name, "\x00\r\n") {
		return User{}, ErrDenied
	}
	e, err := d.find(ctx, name)
	if err != nil {
		return User{}, err
	}
	sam := e.GetEqualFoldAttributeValue("sAMAccountName")
	upn := e.GetEqualFoldAttributeValue("userPrincipalName")
	// A search identity must never be usable as a portal login.
	bind := d.cfg.bindUser
	if sam == "" || strings.EqualFold(sam, "Administrator") ||
		strings.EqualFold(bind, e.DN) || strings.EqualFold(bind, upn) ||
		strings.EqualFold(strings.SplitN(bind, "@", 2)[0], sam) ||
		strings.HasSuffix(strings.ToLower(bind), "\\"+strings.ToLower(sam)) {
		return User{}, ErrDenied
	}
	raw := e.GetEqualFoldRawAttributeValue("objectGUID")
	if len(raw) != 16 {
		return User{}, errSearch
	}
	l, err := d.cfg.dial(ctx)
	if err != nil {
		return User{}, err
	}
	defer l.Close()
	if err := l.Bind(e.DN, password); err != nil {
		return User{}, userBindError(err)
	}
	// Fail closed if the searched DN was reassigned before the user bind.
	verifiedGUID, err := baseSearch(l, e.DN, "objectGUID")
	if err != nil || verifiedGUID != string(raw) {
		return User{}, errSearch
	}
	display := e.GetEqualFoldAttributeValue("displayName")
	if display == "" {
		display = sam
	}
	return User{GUID: formatGUID(raw), Name: display}, nil
}

// AD stores the first three GUID fields in little-endian order.
func formatGUID(b []byte) string {
	return fmt.Sprintf("%08x-%04x-%04x-%x-%x", binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint16(b[4:]), binary.LittleEndian.Uint16(b[6:]), b[8:10], b[10:])
}

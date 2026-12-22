// Package ad authenticates portal users against a single AD DS directory.
package ad

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/go-ldap/ldap/v3"
	"github.com/joho/godotenv"
)

type Config struct {
	address, bindUser, password, baseDN, groupDN string
	tlsConfig                                    *tls.Config
}

// Load keeps the secret out of the process environment and child processes.
func Load(path string) (Config, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Config{}, errors.New(".env を読み取れません。設定ファイルを確認してください")
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return Config{}, errors.New(".env は所有者のみ読み書きできる通常ファイルにしてください（chmod 600 .env）")
	}
	env, err := godotenv.Read(path)
	if err != nil {
		return Config{}, errors.New(".env の書式が正しくありません")
	}
	get := func(key string) string { return strings.TrimSpace(env[key]) }
	ip := net.ParseIP(get("AD_SERVER_IP"))
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return Config{}, errors.New("AD_SERVER_IP にWindows ServerのIPアドレスを設定してください")
	}
	port := 636
	if get("AD_PORT") != "" {
		port, err = strconv.Atoi(get("AD_PORT"))
		if err != nil || port < 1 || port > 65535 {
			return Config{}, errors.New("AD_PORT が無効です")
		}
	}
	if env["AD_ADMIN_PASSWORD"] == "" {
		return Config{}, errors.New("AD_ADMIN_PASSWORD が必要です")
	}
	name := get("AD_TLS_SERVER_NAME")
	if name == "" {
		name = ip.String()
	}
	tc := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: name}
	if ca := get("AD_CA_FILE"); ca != "" {
		roots := x509.NewCertPool()
		pem, err := os.ReadFile(ca)
		if err != nil || !roots.AppendCertsFromPEM(pem) {
			return Config{}, errors.New("AD_CA_FILE のCA証明書を読み取れません")
		}
		tc.RootCAs = roots
	}
	for _, k := range []string{"AD_BASE_DN", "AD_ALLOWED_GROUP_DN"} {
		if v := get(k); v != "" {
			if _, err := ldap.ParseDN(v); err != nil {
				return Config{}, errors.New(k + " のDNが無効です")
			}
		}
	}
	return Config{
		address:   net.JoinHostPort(ip.String(), strconv.Itoa(port)),
		password:  env["AD_ADMIN_PASSWORD"],
		bindUser:  get("AD_BIND_USER"),
		baseDN:    get("AD_BASE_DN"),
		groupDN:   get("AD_ALLOWED_GROUP_DN"),
		tlsConfig: tc,
	}, nil
}

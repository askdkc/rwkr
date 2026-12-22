package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"rwkr/internal/ad"
	"rwkr/internal/portal"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	env := flag.String("env", ".env", "server-only AD settings")
	check := flag.Bool("check-ldap", false, "verify LDAPS, bind and base search, then exit")
	listen := flag.String("listen", "127.0.0.1:8080", "listen address")
	origin := flag.String("origin", "", "browser origin; defaults to scheme://listen")
	cert := flag.String("cert", "", "HTTPS certificate chain")
	key := flag.String("key", "", "HTTPS private key")
	flag.Parse()
	cfg, err := ad.Load(*env)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	directory, err := ad.Open(ctx, cfg)
	if err != nil {
		return err
	}
	if *check {
		fmt.Println("LDAPS接続、検索用バインド、検索基点の確認に成功しました。")
		return nil
	}
	host, _, err := net.SplitHostPort(*listen)
	if err != nil {
		return err
	}
	scheme := "https"
	if *cert == "" && *key == "" {
		if !net.ParseIP(host).IsLoopback() {
			return errors.New("HTTPはループバック限定です。-cert と -key でHTTPSを有効にしてください")
		}
		scheme = "http"
	} else if *cert == "" || *key == "" {
		return errors.New("-cert と -key は両方指定してください")
	}
	if *origin == "" {
		*origin = scheme + "://" + *listen
	}
	u, err := url.Parse(*origin)
	if err != nil || u.Host == "" || *origin != scheme+"://"+u.Host || (scheme == "http" && u.Host != *listen) {
		return errors.New("-origin が無効です。スキームとホスト・ポートだけを指定してください")
	}
	assignments, err := portal.LoadAssignments("assignments.json")
	if err != nil {
		return err
	}
	assets := os.DirFS("web/dist")
	if _, err := fs.Stat(assets, "index.html"); err != nil {
		return errors.New("先に npm --prefix web run build を実行してください")
	}
	server := &http.Server{
		Addr: *listen, Handler: portal.New(directory, assignments, assets, *origin),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 32 << 10, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}
	go func() {
		<-ctx.Done()
		deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(deadline)
	}()
	log.Printf("rwkr %s", *origin)
	if scheme == "https" {
		err = server.ListenAndServeTLS(*cert, *key)
	} else {
		err = server.ListenAndServe()
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

package main

import (
	"net/http"
	"net/url"
	"strings"
)

// proxyFor — сначала HTTPS_PROXY/HTTP_PROXY, иначе системный прокси Windows (VPN-клиенты вроде v2rayN ставят только его).
// Читается на каждое подключение: включил/выключил VPN — следующее переподключение это учтёт.
func proxyFor(r *http.Request) (*url.URL, error) {
	if u, err := http.ProxyFromEnvironment(r); u != nil || err != nil {
		return u, err
	}
	if h := r.URL.Hostname(); h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return nil, nil
	}
	srv, bypass := sysProxy()
	if srv == "" {
		return nil, nil
	}
	h := strings.ToLower(r.URL.Hostname())
	for _, b := range strings.Split(bypass, ";") {
		b = strings.ToLower(strings.TrimSpace(b))
		if b == "" {
			continue
		}
		if b == "<local>" {
			if !strings.Contains(h, ".") || h == "127.0.0.1" || h == "::1" {
				return nil, nil
			}
			continue
		}
		if b == h || (strings.HasPrefix(b, "*") && strings.HasSuffix(h, strings.TrimPrefix(b, "*"))) {
			return nil, nil
		}
	}
	if strings.Contains(srv, "=") { // "http=h:p;https=h:p;socks=h:p"
		m := map[string]string{}
		for _, p := range strings.Split(srv, ";") {
			if k, v, ok := strings.Cut(p, "="); ok {
				m[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
			}
		}
		switch {
		case m["https"] != "":
			srv = "http://" + m["https"]
		case m["http"] != "":
			srv = "http://" + m["http"]
		case m["socks"] != "":
			srv = "socks5://" + m["socks"]
		default:
			return nil, nil
		}
	} else if !strings.Contains(srv, "://") {
		srv = "http://" + srv
	}
	return url.Parse(srv)
}

func init() {
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		t.Proxy = proxyFor // вход, обновление и т.п. тоже через системный прокси
	}
}

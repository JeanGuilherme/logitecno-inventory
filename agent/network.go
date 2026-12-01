package main

import (
	"net"
	"net/url"
	"time"
)

type NetStatus struct {
	Online bool   `json:"online"`
	PingOK bool   `json:"ping_ok"`
	Dest   string `json:"dest,omitempty"`
}

// checkNetwork testa o host do webhook diretamente, nao 1.1.1.1.
// Rede corporativa com proxy/captive portal passa no ping e falha no POST.
func checkNetwork(webhookURL string) NetStatus {
	host := "1.1.1.1:53"
	dest := "1.1.1.1"

	if u, err := url.Parse(webhookURL); err == nil && u.Host != "" {
		h := u.Hostname()
		port := u.Port()
		if port == "" {
			if u.Scheme == "https" {
				port = "443"
			} else {
				port = "80"
			}
		}
		host = net.JoinHostPort(h, port)
		dest = host
	}

	conn, err := net.DialTimeout("tcp", host, 3*time.Second)
	if err != nil {
		return NetStatus{Online: false, PingOK: false, Dest: dest}
	}
	conn.Close()

	return NetStatus{Online: true, PingOK: true, Dest: dest}
}
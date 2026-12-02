package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// NetStatus viaja dentro do registro JSON e aparece na tela.
// Dest e PingOK ficam por compatibilidade com o codigo ja existente.
type NetStatus struct {
	Online     bool   `json:"online"`
	Dest       string `json:"dest,omitempty"`
	PingOK     bool   `json:"ping_ok"`
	Interface  string `json:"interface,omitempty"`
	IP         string `json:"ip,omitempty"`
	Gateway    string `json:"gateway,omitempty"`
	DNS        string `json:"dns,omitempty"`
	HTTPStatus int    `json:"http_status,omitempty"`
	Attempts   int    `json:"attempts,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// hostDeURL extrai apenas o host de uma URL, sem porta e sem caminho.
func hostDeURL(u string) string {
	s := strings.TrimSpace(u)
	if s == "" {
		return ""
	}
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if strings.HasPrefix(s, "[") {
		if i := strings.Index(s, "]"); i >= 0 {
			return s[1:i]
		}
		return s
	}
	if i := strings.Index(s, ":"); i >= 0 {
		s = s[:i]
	}
	return s
}

// pingTCP testa alcance com conexao TCP de verdade.
// ICMP exige socket raw e binario ping, que o initramfs nao tem.
func pingTCP(host string, timeout time.Duration) bool {
	if host == "" {
		return false
	}
	for _, porta := range []string{"443", "80"} {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(host, porta), timeout)
		if err == nil {
			c.Close()
			return true
		}
	}
	return false
}

// estadoRede le a pilha real, sem executar binario externo.
func estadoRede() (iface, ip, gw, dns string) {
	ifs, err := net.Interfaces()
	if err == nil {
		for _, i := range ifs {
			if i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagUp == 0 {
				continue
			}
			addrs, _ := i.Addrs()
			for _, a := range addrs {
				ipn, ok := a.(*net.IPNet)
				if !ok {
					continue
				}
				v4 := ipn.IP.To4()
				if v4 == nil || v4.IsLinkLocalUnicast() {
					continue
				}
				iface = i.Name
				ip = v4.String()
				break
			}
			if ip != "" {
				break
			}
		}
	}

	if b, err := os.ReadFile("/proc/net/route"); err == nil {
		for _, l := range strings.Split(string(b), "\n")[1:] {
			f := strings.Fields(l)
			if len(f) < 3 {
				continue
			}
			if iface != "" && f[0] != iface {
				continue
			}
			if f[1] == "00000000" && f[2] != "00000000" {
				var n uint32
				fmt.Sscanf(f[2], "%x", &n)
				gw = fmt.Sprintf("%d.%d.%d.%d",
					byte(n), byte(n>>8), byte(n>>16), byte(n>>24))
				break
			}
		}
	}

	if b, err := os.ReadFile("/etc/resolv.conf"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			l = strings.TrimSpace(l)
			if strings.HasPrefix(l, "nameserver") {
				f := strings.Fields(l)
				if len(f) >= 2 {
					dns = f[1]
					break
				}
			}
		}
	}
	return
}

func estadoRedeStatus() NetStatus {
	iface, ip, gw, dns := estadoRede()
	return NetStatus{
		Online:    ip != "",
		Interface: iface,
		IP:        ip,
		Gateway:   gw,
		DNS:       dns,
	}
}

// checkNetwork mantem a assinatura antiga e preenche Dest/PingOK.
func checkNetwork(url string) NetStatus {
	st := estadoRedeStatus()
	st.Dest = hostDeURL(url)

	if st.IP == "" {
		st.Reason = "interface sem IP (DHCP nao aplicou endereco)"
		return st
	}
	if st.Dest == "" {
		st.Reason = "URL invalida ou vazia"
		return st
	}

	st.PingOK = pingTCP(st.Dest, 4*time.Second)
	if !st.PingOK {
		st.Reason = "destino " + st.Dest + " nao respondeu (TCP 443/80)"
	}
	return st
}

// enviarWebhook faz POST do inventario e devolve o motivo exato da falha.
func enviarWebhook(inv Inventory, cfg Config) NetStatus {
	st := estadoRedeStatus()
	st.Dest = hostDeURL(cfg.WebhookURL)

	switch {
	case cfg.WebhookURL == "":
		st.Reason = "WEBHOOK_URL vazio no config.env"
		return st
	case st.IP == "":
		st.Reason = "interface sem IP (DHCP nao aplicou endereco)"
		return st
	case st.DNS == "" && strings.HasPrefix(cfg.WebhookURL, "https://"):
		st.Reason = "sem DNS em /etc/resolv.conf — HTTPS nao resolve o nome"
		return st
	}

	st.PingOK = pingTCP(st.Dest, 4*time.Second)

	body, err := json.Marshal(inv)
	if err != nil {
		st.Reason = "falha ao serializar JSON: " + err.Error()
		return st
	}

	tr := &http.Transport{
		Proxy:               nil,
		DialContext:         (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		DisableKeepAlives:   true,
	}
	if cfg.WebhookInsecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}

	timeout := cfg.WebhookTimeout
	if timeout <= 0 {
		timeout = 12
	}
	cli := &http.Client{
		Timeout:   time.Duration(timeout) * time.Second,
		Transport: tr,
	}

	inicio := time.Now()
	ultimo := "sem tentativa"

	for i := 1; i <= 3; i++ {
		st.Attempts = i

		req, err := http.NewRequest("POST", cfg.WebhookURL, bytes.NewReader(body))
		if err != nil {
			st.Reason = "URL invalida: " + err.Error()
			return st
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "LogiTecno-Inventory/"+schemaVersion)
		if inv.Lote != "" {
			req.Header.Set("X-Lote", inv.Lote)
		}
		if inv.IDMSCM != "" {
			req.Header.Set("X-Id-Mscm", inv.IDMSCM)
		}
		if cfg.WebhookToken != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.WebhookToken)
		}

		resp, err := cli.Do(req)
		if err != nil {
			ultimo = simplificarErro(err)
			time.Sleep(time.Duration(i) * time.Second)
			continue
		}

		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()

		st.HTTPStatus = resp.StatusCode
		st.DurationMs = time.Since(inicio).Milliseconds()

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			st.Online = true
			st.Reason = ""
			return st
		}

		ultimo = fmt.Sprintf("HTTP %d", resp.StatusCode)
		time.Sleep(time.Duration(i) * time.Second)
	}

	st.DurationMs = time.Since(inicio).Milliseconds()
	st.Reason = fmt.Sprintf("%d tentativas: %s", st.Attempts, ultimo)
	return st
}

// sendInventory mantem a assinatura antiga, baseada em error.
func sendInventory(inv Inventory, url string) error {
	cfg := Config{WebhookURL: url, WebhookTimeout: 12}
	st := enviarWebhook(inv, cfg)
	if st.Online {
		return nil
	}
	return fmt.Errorf("%s", st.Reason)
}

// simplificarErro traduz erro de rede em algo acionavel no campo.
func simplificarErro(err error) string {
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "no such host"):
		return "DNS nao resolveu o nome"
	case strings.Contains(s, "network is unreachable"):
		return "sem rota para a internet (gateway ausente)"
	case strings.Contains(s, "no route to host"):
		return "sem rota ate o servidor"
	case strings.Contains(s, "i/o timeout"), strings.Contains(s, "deadline exceeded"):
		return "tempo esgotado (servidor nao respondeu)"
	case strings.Contains(s, "connection refused"):
		return "conexao recusada"
	case strings.Contains(s, "connection reset"):
		return "conexao encerrada pelo servidor"
	case strings.Contains(s, "certificate"), strings.Contains(s, "x509"):
		return "certificado TLS invalido (relogio errado ou CA ausente)"
	}
	return err.Error()
}
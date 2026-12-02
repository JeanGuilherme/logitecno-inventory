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

// NetStatus acompanha o registro. Online reflete a existencia de IP no
// momento da gravacao local, nao o sucesso do POST (que vem depois).
type NetStatus struct {
	Online     bool   `json:"online"`
	Interface  string `json:"interface,omitempty"`
	IP         string `json:"ip,omitempty"`
	Gateway    string `json:"gateway,omitempty"`
	DNS        string `json:"dns,omitempty"`
	HTTPStatus int    `json:"http_status,omitempty"`
	Attempts   int    `json:"attempts,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"`
	Reason     string `json:"reason,omitempty"`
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

// estadoRede le o estado real da pilha, sem executar binario externo.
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
			if f[0] != "" && iface != "" && f[0] != iface {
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

// enviarWebhook faz POST do inventario e devolve o motivo exato de qualquer
// falha. Nao engole erro: a razao vai para a tela e para o log.
func enviarWebhook(inv Inventory, cfg Config) NetStatus {
	st := estadoRedeStatus()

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

	cli := &http.Client{
		Timeout:   time.Duration(cfg.WebhookTimeout) * time.Second,
		Transport: tr,
	}

	inicio := time.Now()
	var ultimo string

	for i := 1; i <= 3; i++ {
		st.Attempts = i

		req, err := http.NewRequest("POST", cfg.WebhookURL, bytes.NewReader(body))
		if err != nil {
			st.Reason = "URL invalida: " + err.Error()
			return st
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "LogiTecno-Inventory/"+schemaVersion)
		req.Header.Set("X-Lote", inv.Lote)
		req.Header.Set("X-Id-Mscm", inv.IDMSCM)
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
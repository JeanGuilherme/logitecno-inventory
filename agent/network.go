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
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type NetStatus struct {
	Online      bool   `json:"online"`
	Dest        string `json:"dest,omitempty"`
	PingOK      bool   `json:"ping_ok"`
	Interface   string `json:"interface,omitempty"`
	IP          string `json:"ip,omitempty"`
	Gateway     string `json:"gateway,omitempty"`
	DNS         string `json:"dns,omitempty"`
	HTTPStatus  int    `json:"http_status,omitempty"`
	Attempts    int    `json:"attempts,omitempty"`
	DurationMs  int64  `json:"duration_ms,omitempty"`
	Reason      string `json:"reason,omitempty"`
	Response    string `json:"response,omitempty"`
	RedeRetries int    `json:"rede_retries,omitempty"`
}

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

func ehIP(s string) bool { return net.ParseIP(s) != nil }

func pingTCP(host string, timeout time.Duration) bool {
	if host == "" {
		return false
	}
	for _, porta := range []string{"80", "443"} {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(host, porta), timeout)
		if err == nil {
			c.Close()
			return true
		}
	}
	return false
}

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
		st.Reason = "destino " + st.Dest + " nao respondeu (TCP 80/443)"
	}
	return st
}

func enviarWebhook(inv Inventory, cfg Config) NetStatus {
	corpo, err := json.Marshal(inv)
	if err != nil {
		st := estadoRedeStatus()
		st.Reason = "falha ao serializar JSON: " + err.Error()
		return st
	}
	return postJSON(cfg.WebhookURL, corpo, inv, cfg)
}

func postJSON(destino string, corpo []byte, inv Inventory, cfg Config) NetStatus {
	st := estadoRedeStatus()
	st.Dest = hostDeURL(destino)

	switch {
	case destino == "":
		st.Reason = "WEBHOOK_URL vazio no config.env"
		return st
	case st.IP == "":
		st.Reason = "interface sem IP (DHCP nao aplicou endereco)"
		return st
	case st.Dest == "":
		st.Reason = "URL invalida: " + destino
		return st
	case !ehIP(st.Dest) && st.DNS == "":
		st.Reason = "sem nameserver em /etc/resolv.conf — nome " + st.Dest + " nao resolve"
		return st
	}

	st.PingOK = pingTCP(st.Dest, 4*time.Second)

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
		timeout = 15
	}

	cli := &http.Client{
		Timeout:   time.Duration(timeout) * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	cab := cfg.WebhookTokenHeader
	if cab == "" {
		cab = "X-Webhook-Token"
	}

	inicio := time.Now()
	ultimo := "sem tentativa"

	for i := 1; i <= 3; i++ {
		st.Attempts = i

		req, err := http.NewRequest("POST", destino, bytes.NewReader(corpo))
		if err != nil {
			st.Reason = "URL invalida: " + err.Error()
			logWebhook("ERRO", destino, 0, "", st.Reason)
			return st
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "LogiTecno-Inventory/"+schemaVersion)
		if inv.Lote != "" {
			req.Header.Set("X-Lote", inv.Lote)
		}
		if inv.IDMSCM != "" {
			req.Header.Set("X-Id-Mscm", inv.IDMSCM)
		}
		if cfg.WebhookToken != "" {
			req.Header.Set(cab, cfg.WebhookToken)
		}

		resp, err := cli.Do(req)
		if err != nil {
			ultimo = simplificarErro(err)
			logWebhook("REDE", destino, 0, "", ultimo)
			time.Sleep(time.Duration(i) * time.Second)
			continue
		}

		b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		resp.Body.Close()

		corpoResp := strings.TrimSpace(string(b))
		st.HTTPStatus = resp.StatusCode
		st.Response = truncar(corpoResp, 300)
		st.DurationMs = time.Since(inicio).Milliseconds()

		logWebhook("HTTP", destino, resp.StatusCode, st.Response, "")

		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			st.Reason = fmt.Sprintf(
				"HTTP %d redirect para %q — 301/302 descartam o corpo do POST",
				resp.StatusCode, resp.Header.Get("Location"))
			return st
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if cfg.WebhookOKMatch == "" {
				st.Online = true
				st.Reason = ""
				return st
			}
			if strings.Contains(corpoResp, cfg.WebhookOKMatch) {
				st.Online = true
				st.Reason = ""
				return st
			}
			st.Reason = fmt.Sprintf("HTTP %d mas a resposta nao contem %q: %s",
				resp.StatusCode, cfg.WebhookOKMatch, truncar(corpoResp, 160))
			return st
		}

		ultimo = fmt.Sprintf("HTTP %d %s", resp.StatusCode, truncar(corpoResp, 120))
		time.Sleep(time.Duration(i) * time.Second)
	}

	st.DurationMs = time.Since(inicio).Milliseconds()
	st.Reason = fmt.Sprintf("%d tentativas: %s", st.Attempts, ultimo)
	return st
}

func logWebhook(tipo, url string, status int, corpo, obs string) {
	qp := queuePath()
	if qp == "" {
		return
	}
	f, err := os.OpenFile(filepath.Join(filepath.Dir(qp), "webhook.log"),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return
	}
	defer f.Close()

	fmt.Fprintf(f, "%s [%s] %s status=%d obs=%q corpo=%q\n",
		time.Now().Format("2006-01-02 15:04:05"), tipo, url, status, obs, corpo)
	f.Sync()
}

func rodarTesteWebhook(caminhoConfig string) {
	os.Setenv("LOGITECNO_CONFIG", caminhoConfig)
	cfg := loadConfig()

	fmt.Printf("\nURL:      %s\n", cfg.WebhookURL)
	fmt.Printf("Header:   %s\n", valorOuTraco(cfg.WebhookTokenHeader))
	fmt.Printf("Token:    %s\n", mascarar(cfg.WebhookToken))
	fmt.Printf("OK match: %s\n\n", valorOuTraco(cfg.WebhookOKMatch))

	inv := Inventory{Lote: cfg.Lote, IDMSCM: cfg.IDMSCM}
	corpo := []byte(`{"teste":"logitecno","origem":"--webhook-test"}`)

	qp := filepath.Join(filepath.Dir(caminhoConfig), "coletas", "queue.jsonl")
	if b, err := os.ReadFile(qp); err == nil {
		linhas := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(linhas) > 0 && strings.TrimSpace(linhas[len(linhas)-1]) != "" {
			corpo = []byte(linhas[len(linhas)-1])
			var tmp Inventory
			if json.Unmarshal(corpo, &tmp) == nil {
				inv = tmp
				if inv.Lote == "" {
					inv.Lote = cfg.Lote
				}
				if inv.IDMSCM == "" {
					inv.IDMSCM = cfg.IDMSCM
				}
			}
			fmt.Printf("Payload: ultimo registro de %s (%d bytes)\n\n", qp, len(corpo))
		}
	}

	st := postJSON(cfg.WebhookURL, corpo, inv, cfg)

	fmt.Printf("status:    %d\n", st.HTTPStatus)
	fmt.Printf("tentativa: %d\n", st.Attempts)
	fmt.Printf("duracao:   %dms\n", st.DurationMs)
	fmt.Printf("entregue:  %v\n", st.Online)
	if st.Response != "" {
		fmt.Printf("resposta:  %s\n", st.Response)
	}
	if st.Reason != "" {
		fmt.Printf("motivo:    %s\n", st.Reason)
	}
	fmt.Println()
}

func mascarar(s string) string {
	if s == "" {
		return "-"
	}
	if len(s) <= 8 {
		return "***"
	}
	return s[:4] + "..." + s[len(s)-4:] + fmt.Sprintf(" (%d chars)", len(s))
}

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

// ---- diagnostico e renegociacao ----

const scriptDHCP = `#!/bin/busybox sh
case "$1" in
  deconfig)
    ifconfig "$interface" 0.0.0.0 2>/dev/null
    ;;
  bound|renew)
    ifconfig "$interface" "$ip" netmask "$subnet" 2>/dev/null
    if [ -n "$router" ]; then
      route del default 2>/dev/null
      for r in $router; do
        route add default gw "$r" 2>/dev/null && break
      done
    fi
    : > /etc/resolv.conf
    for d in $dns; do echo "nameserver $d" >> /etc/resolv.conf; done
    ;;
esac
`

func bb(args ...string) {
	exe := "/bin/busybox"
	if _, err := os.Stat(exe); err != nil {
		p, err := exec.LookPath("busybox")
		if err != nil {
			return
		}
		exe = p
	}
	_ = exec.Command(exe, args...).Run()
}

func primeiraInterface() string {
	dirs, _ := filepath.Glob("/sys/class/net/*")
	for _, d := range dirs {
		n := filepath.Base(d)
		if n == "lo" {
			continue
		}
		if _, err := os.Stat(filepath.Join(d, "device")); err != nil {
			continue
		}
		return n
	}
	return ""
}

func textoCabo(iface string) string {
	if iface == "" {
		return "sem interface"
	}
	if b, err := os.ReadFile("/sys/class/net/" + iface + "/carrier"); err == nil {
		if strings.TrimSpace(string(b)) == "1" {
			return "conectado"
		}
		return "desconectado"
	}
	if b, err := os.ReadFile("/sys/class/net/" + iface + "/operstate"); err == nil {
		if strings.TrimSpace(string(b)) == "up" {
			return "conectado"
		}
		return "desconectado"
	}
	return "desconhecido"
}

func renovarRede() {
	iface := primeiraInterface()
	if iface == "" {
		return
	}

	if _, err := os.Stat("/tmp/dhcp.sh"); err != nil {
		if err := os.WriteFile("/tmp/dhcp.sh", []byte(scriptDHCP), 0755); err != nil {
			return
		}
	}

	bb("ifconfig", iface, "up")
	bb("udhcpc", "-i", iface, "-s", "/tmp/dhcp.sh", "-n", "-q", "-t", "6", "-T", "3")
}

func sincronizarRelogio() {
	bb("hwclock", "-s")
	bb("ntpd", "-q", "-n", "-p", "pool.ntp.org")
}

func verificarConexao(cfg Config) NetStatus {
	st := estadoRedeStatus()
	st.Dest = hostDeURL(cfg.WebhookURL)

	if st.Interface == "" {
		st.Interface = primeiraInterface()
	}

	if st.IP == "" {
		switch {
		case st.Interface == "":
			st.Reason = "nenhuma interface de rede no sistema"
		case textoCabo(st.Interface) == "desconectado":
			st.Reason = "cabo de rede desconectado em " + st.Interface
		default:
			st.Reason = "sem IP em " + st.Interface + " (DHCP nao entregou)"
		}
		return st
	}

	if st.Dest == "" {
		st.Reason = "WEBHOOK_URL invalida"
		return st
	}
	if !ehIP(st.Dest) && st.DNS == "" {
		st.Reason = "sem DNS em /etc/resolv.conf — " + st.Dest + " nao resolve"
		return st
	}
	if !pingTCP(st.Dest, 3*time.Second) {
		st.Reason = st.Dest + " nao respondeu em TCP 80/443"
		return st
	}

	st.PingOK = true
	st.Online = true
	return st
}

func conexaoOK(st NetStatus) bool {
	return st.IP != "" && st.PingOK
}

func motivoRede(st NetStatus) string {
	if st.Reason != "" {
		return st.Reason
	}
	if st.IP == "" {
		return "interface sem endereco IP"
	}
	return "rede indisponivel"
}
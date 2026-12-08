package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	WebhookURL         string
	WebhookToken       string
	WebhookTokenHeader string
	WebhookOKMatch     string
	WebhookTimeout     int
	WebhookInsecure    bool
	Lote               string
	Operador          string
	PerguntarOperador bool
	IDMSCM             string
	IDFornecedor       string
	ForceOffline       bool
	SemPrompt          bool
	Confirmar          bool
	TempoConfirmar     int
	Debug              bool
	Path               string
	RedeTentativas 	   int
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func loadConfig() Config {
	cfg := Config{
		WebhookURL:     os.Getenv("LOGITECNO_WEBHOOK_URL"),
		WebhookToken:   os.Getenv("LOGITECNO_WEBHOOK_TOKEN"),
		WebhookTokenHeader: "X-Webhook-Token",
		WebhookTimeout: 15,
		Lote:           os.Getenv("LOGITECNO_LOTE"),
		Operador:     os.Getenv("LOGITECNO_OPERADOR"),
		IDMSCM:         os.Getenv("LOGITECNO_ID_MSCM"),
		IDFornecedor:   os.Getenv("LOGITECNO_ID_FORNECEDOR"),
		ForceOffline:   os.Getenv("LOGITECNO_OFFLINE") == "1",
		SemPrompt:      os.Getenv("LOGITECNO_SEM_PROMPT") == "1",
		Confirmar:      os.Getenv("LOGITECNO_CONFIRMAR") != "0",
		Debug:          os.Getenv("LOGITECNO_DEBUG") == "1",
		TempoConfirmar: 0,
		Path:           envOr("LOGITECNO_CONFIG", "/mnt/config.env"),
		RedeTentativas: 2,
	}

	f, err := os.Open(cfg.Path)
	if err != nil {
		return cfg
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		linha := strings.TrimSpace(sc.Text())
		if linha == "" || strings.HasPrefix(linha, "#") {
			continue
		}
		k, v, ok := strings.Cut(linha, "=")
		if !ok {
			continue
		}
		chave := strings.TrimSpace(k)
		valor := strings.Trim(strings.TrimSpace(v), `"'`)

		switch chave {
		case "LOTE":
			if cfg.Lote == "" {
				cfg.Lote = valor
			}
		case "OPERADOR":
			if cfg.Operador == "" {
				cfg.Operador = valor
			}
		case "PERGUNTAR_OPERADOR":
			cfg.PerguntarOperador = valor == "1"
		case "ID_MSCM":
			if cfg.IDMSCM == "" {
				cfg.IDMSCM = valor
			}
		case "WEBHOOK_URL":
			if cfg.WebhookURL == "" {
				cfg.WebhookURL = valor
			}
		case "WEBHOOK_TOKEN":
			if cfg.WebhookToken == "" {
				cfg.WebhookToken = valor
			}
		case "WEBHOOK_TIMEOUT":
			if n, err := strconv.Atoi(valor); err == nil && n > 0 {
				cfg.WebhookTimeout = n
			}
		case "WEBHOOK_INSECURE":
			cfg.WebhookInsecure = valor == "1"
		case "ID_FORNECEDOR":
			if cfg.IDFornecedor == "" {
				cfg.IDFornecedor = valor
			}
		case "OFFLINE":
			cfg.ForceOffline = valor == "1"
		case "SEM_PROMPT":
			if valor == "1" {
				cfg.SemPrompt = true
			}
		case "CONFIRMAR":
			cfg.Confirmar = valor != "0"
		case "TEMPO_CONFIRMA":
			if n, err := strconv.Atoi(valor); err == nil && n >= 0 {
				cfg.TempoConfirmar = n
			}
		case "DEBUG":
			if valor == "1" {
				cfg.Debug = true
			}
		case "WEBHOOK_TOKEN_HEADER":
			if valor != "" {
				cfg.WebhookTokenHeader = valor
			}
		case "WEBHOOK_OK_MATCH":
			cfg.WebhookOKMatch = valor
		}
		case "REDE_TENTATIVAS":
			if n, err := strconv.Atoi(valor); err == nil && n >= 0 {
				cfg.RedeTentativas = n
			}
	}
	return cfg
}

func proximoID(atual string) (string, error) {
	s := strings.TrimSpace(atual)
	if s == "" {
		return "", fmt.Errorf("ID vazio")
	}
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return "", fmt.Errorf("ID nao numerico: %q", s)
	}
	saida := strconv.FormatUint(n+1, 10)
	for len(saida) < len(s) {
		saida = "0" + saida
	}
	return saida, nil
}

func gravarChave(caminho, chave, valor string) error {
	b, err := os.ReadFile(caminho)
	if err != nil {
		return err
	}

	linhas := strings.Split(string(b), "\n")
	achou := false

	for i, l := range linhas {
		limpa := strings.TrimSpace(l)
		if limpa == "" || strings.HasPrefix(limpa, "#") {
			continue
		}
		k, _, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		if strings.TrimSpace(k) == chave {
			linhas[i] = chave + "=" + valor
			achou = true
		}
	}

	if !achou {
		linhas = append(linhas, chave+"="+valor)
	}

	return gravarAtomico(caminho, []byte(strings.Join(linhas, "\n")))
}

func gravarAtomico(caminho string, dados []byte) error {
	dir := filepath.Dir(caminho)

	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	nomeTmp := tmp.Name()

	if _, err := tmp.Write(dados); err != nil {
		tmp.Close()
		os.Remove(nomeTmp)
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(nomeTmp)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(nomeTmp)
		return err
	}

	if err := os.Rename(nomeTmp, caminho); err != nil {
		os.Remove(caminho)
		if err2 := os.Rename(nomeTmp, caminho); err2 != nil {
			os.Remove(nomeTmp)
			return err2
		}
	}

	syncDir(dir)
	return nil
}
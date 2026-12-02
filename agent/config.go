package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// LOTE identifica a OPERACAO (fixo). IDMSCM identifica a MAQUINA (incremental).
type Config struct {
	WebhookURL     string
	Lote           string
	IDMSCM         string
	IDFornecedor   string
	ForceOffline   bool
	SemPrompt      bool
	Confirmar      bool
	TempoConfirmar int // 0 = espera infinita
	Debug          bool
	Path           string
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
		Lote:           os.Getenv("LOGITECNO_LOTE"),
		IDMSCM:         os.Getenv("LOGITECNO_ID_MSCM"),
		IDFornecedor:   os.Getenv("LOGITECNO_ID_FORNECEDOR"),
		ForceOffline:   os.Getenv("LOGITECNO_OFFLINE") == "1",
		SemPrompt:      os.Getenv("LOGITECNO_SEM_PROMPT") == "1",
		Confirmar:      os.Getenv("LOGITECNO_CONFIRMAR") == "1",
		Debug:          os.Getenv("LOGITECNO_DEBUG") == "1",
		TempoConfirmar: 0,
		Path:           envOr("LOGITECNO_CONFIG", "/mnt/config.env"),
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
		case "ID_MSCM":
			if cfg.IDMSCM == "" {
				cfg.IDMSCM = valor
			}
		case "WEBHOOK_URL":
			if cfg.WebhookURL == "" {
				cfg.WebhookURL = valor
			}
		case "ID_FORNECEDOR":
			if cfg.IDFornecedor == "" {
				cfg.IDFornecedor = valor
			}
		case "OFFLINE":
			if valor == "1" {
				cfg.ForceOffline = true
			}
		case "SEM_PROMPT":
			if valor == "1" {
				cfg.SemPrompt = true
			}
		case "CONFIRMAR":
			if valor == "1" {
				cfg.Confirmar = true
			}
		case "TEMPO_CONFIRMA":
			if n, err := strconv.Atoi(valor); err == nil && n >= 0 {
				cfg.TempoConfirmar = n
			}
		case "DEBUG":
			if valor == "1" {
				cfg.Debug = true
			}
		}
	}
	return cfg
}

// proximoID incrementa preservando o zero-padding: "000600" -> "000601".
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

// gravarIDMSCM troca APENAS a linha ID_MSCM. LOTE nunca e tocado.
func gravarIDMSCM(caminho, novoID string) error {
	b, err := os.ReadFile(caminho)
	if err != nil {
		return err
	}

	linhas := strings.Split(string(b), "\n")
	alteradas := 0

	for i, l := range linhas {
		limpa := strings.TrimSpace(l)
		if limpa == "" || strings.HasPrefix(limpa, "#") {
			continue
		}
		k, _, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		if strings.TrimSpace(k) == "ID_MSCM" {
			linhas[i] = "ID_MSCM=" + novoID
			alteradas++
		}
	}

	if alteradas == 0 {
		linhas = append(linhas, "ID_MSCM="+novoID)
	}

	return gravarAtomico(caminho, []byte(strings.Join(linhas, "\n")))
}

// gravarAtomico evita config.env truncado se faltar energia no meio.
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
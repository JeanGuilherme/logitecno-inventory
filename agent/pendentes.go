package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const maxPendentes = 200

func pendentesPath() string {
	return filepath.Join(filepath.Dir(queuePath()), "pendentes.jsonl")
}

func enfileirarPendente(inv Inventory) error {
	linha, err := json.Marshal(inv)
	if err != nil {
		return err
	}
	chave := inv.Lote + "|" + inv.IDMSCM

	p := pendentesPath()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return err
	}

	existentes, _ := lerPendentes()
	for _, e := range existentes {
		if e.chave == chave {
			return nil
		}
	}

	if len(existentes) >= maxPendentes {
		existentes = existentes[len(existentes)-maxPendentes+1:]
		_ = reescreverPendentes(existentes)
	}

	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return err
	}
	defer f.Close()

	if _, err := f.Write(append(linha, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

type pendente struct {
	chave string
	linha []byte
}

func lerPendentes() ([]pendente, error) {
	f, err := os.Open(pendentesPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var out []pendente
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	for sc.Scan() {
		l := bytes.TrimSpace(sc.Bytes())
		if len(l) == 0 {
			continue
		}
		chave := string(l)
		var inv Inventory
		if json.Unmarshal(l, &inv) == nil && (inv.Lote != "" || inv.IDMSCM != "") {
			chave = inv.Lote + "|" + inv.IDMSCM
		}
		cp := make([]byte, len(l))
		copy(cp, l)
		out = append(out, pendente{chave: chave, linha: cp})
	}
	return out, sc.Err()
}

func reescreverPendentes(ps []pendente) error {
	p := pendentesPath()
	if len(ps) == 0 {
		return os.Remove(p)
	}
	var b bytes.Buffer
	for _, x := range ps {
		b.Write(x.linha)
		b.WriteByte('\n')
	}
	return gravarAtomico(p, b.Bytes())
}

func reenviarPendentes(cfg Config) (int, int) {
	ps, err := lerPendentes()
	if err != nil || len(ps) == 0 {
		return 0, 0
	}

	fmt.Printf("\n  %s%d registro(s) pendente(s) de envio%s\n", cYellow, len(ps), cReset)
	os.Stdout.Sync()

	var restantes []pendente
	enviados := 0

	for i, x := range ps {
		var inv Inventory
		_ = json.Unmarshal(x.linha, &inv)

		st := postJSON(cfg.WebhookURL, x.linha, inv, cfg)
		if st.Online {
			enviados++
			fmt.Printf("  %sOK%s  pendente %d/%d: ID %s\n",
				cGreen, cReset, i+1, len(ps), valorOuTraco(inv.IDMSCM))
			continue
		}

		restantes = append(restantes, x)
		restantes = append(restantes, ps[i+1:]...)
		printWarn("pendente " + valorOuTraco(inv.IDMSCM) + " falhou: " + motivoRede(st))
		break
	}

	if err := reescreverPendentes(restantes); err != nil {
		printWarn("nao atualizou pendentes: " + err.Error())
	}
	return enviados, len(restantes)
}
package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const (
	cReset  = "\033[0m"
	cBold   = "\033[1m"
	cRed    = "\033[1;31m"
	cGreen  = "\033[1;32m"
	cYellow = "\033[1;33m"
	cGray   = "\033[0;37m"
	cWhite  = "\033[1;37m"
	cCyan   = "\033[0;36m"
)

func limparTela() {
	fmt.Print("\033[?25h\033[2J\033[H")
}

func printCabecalho(cfg Config) {
	linha := strings.Repeat("=", largura)
	fmt.Printf("%s%s%s\n", cCyan, linha, cReset)
	fmt.Printf("%s  LogiTecno Inventory%s\n", cBold, cReset)
	fmt.Printf("%s%s%s\n", cCyan, linha, cReset)

	if cfg.Lote != "" {
		fmt.Printf("  %sLote:%s %s\n", cGray, cReset, cfg.Lote)
	} else {
		fmt.Printf("  %sLote:%s %sNAO DEFINIDO no config.env%s\n", cGray, cReset, cYellow, cReset)
	}

	if cfg.Operador != "" {
		fmt.Printf("  %sOperador:%s %s\n", cGray, cReset, cfg.Operador)
	} else {
		fmt.Printf("  %sOperador:%s %sNAO DEFINIDO no config.env%s\n", cGray, cReset, cYellow, cReset)
	}

	cols := colunasConsole()
	px := larguraGlifo(cols)
	if cols > 0 && px > 0 {
		fmt.Printf("  %sTela:%s %dx%d colunas, glifo %dpx\n",
			cGray, cReset, cols, colunasConsoleLinhas(cols), px)
	}
	if a := avisoTela(); a != "" {
		fmt.Printf("  %s!!%s %s\n", cYellow, cReset, a)
	}
}

func colunasConsoleLinhas(cols int) int {
	w, h, _, _, err := infoFB()
	if err != nil || w <= 0 || h <= 0 || cols <= 0 {
		return 0
	}
	glifo := w / cols
	if glifo <= 0 {
		return 0
	}
	return h / glifo
}

func printHardware(r Resumo) {
	linha := strings.Repeat("=", largura)

	fmt.Printf("\n%s%s%s\n", cCyan, linha, cReset)
	fmt.Printf("%s  HARDWARE DETECTADO%s\n", cBold, cReset)
	fmt.Printf("%s%s%s\n", cCyan, linha, cReset)

	campo := func(rotulo, valor string) {
		if valor == "" {
			valor = "-"
		}
		fmt.Printf("  %s%-11s%s %s\n", cWhite, rotulo, cReset, valor)
	}

	campo("FABRICANTE", r.Fabricante)
	campo("MODELO", r.Modelo)
	campo("SERIAL", r.Serial)
	campo("PROCES.", truncarCampo(r.CPU))
	campo("MEMORIA", memoriaTexto(r))
	campo("BATERIA", linhaBateria(r.TemBateria, r.SaudeBateria, r.CiclosBateria))
	campo("HD", linhaDisco(r.TemHD, r.Discos, r.HDGB, r.HDTipo, r.DiscoGBTotal))
	if r.Chassi != "" {
		campo("CHASSI", r.Chassi)
	}

	fmt.Printf("%s%s%s\n", cCyan, linha, cReset)
}

func printResumo(inv Inventory, cfg Config, res resultado) {
	linha := strings.Repeat("=", largura)
	traco := strings.Repeat("-", largura)
	r := inv.Resumo

	fmt.Printf("\n%s%s%s\n", cGreen, linha, cReset)
	fmt.Printf("%s  COLETA CONCLUIDA%s\n", cBold, cReset)
	fmt.Printf("%s%s%s\n", cGreen, linha, cReset)

	campo := func(rotulo, valor string) {
		if valor == "" {
			valor = "-"
		}
		fmt.Printf("  %s%-11s%s %s\n", cWhite, rotulo, cReset, valor)
	}

	campo("LOTE", r.Lote)
	campo("ID MSCM", r.IDMSCM)
	campo("OPERADOR", r.Operador)
	campo("FORNECEDOR", r.Fornecedor)
	campo("MODELO", r.Modelo)
	campo("SERIAL", r.Serial)
	campo("PROCES.", truncarCampo(r.CPU))
	campo("MEMORIA", memoriaTexto(r))
	campo("BATERIA", linhaBateria(r.TemBateria, r.SaudeBateria, r.CiclosBateria))
	campo("HD", linhaDisco(r.TemHD, r.Discos, r.HDGB, r.HDTipo, r.DiscoGBTotal))
	campo("BIOS SENHA", textoBIOSValor(r.BIOSSenha))

	fmt.Printf("%s%s%s\n", cGray, traco, cReset)

	if res.gravaErr != nil {
		fmt.Printf("  %sXX%s  FALHA AO GRAVAR: %s\n", cRed, cReset, res.gravaErr.Error())
	} else {
		fmt.Printf("  %sOK%s  Gravado em coletas/queue.jsonl (%d registros)\n",
			cGreen, cReset, queueCount())
	}

	if res.proximo != "" {
		fmt.Printf("  %sOK%s  Proximo ID MSCM: %s\n", cGreen, cReset, res.proximo)
	} else if res.errProx != nil {
		fmt.Printf("  %s!!%s  Proximo ID NAO atualizado: %s\n", cYellow, cReset, res.errProx.Error())
	}

	if res.enviado {
		fmt.Printf("  %sOK%s  Webhook enviado (HTTP %d, %dms, %d tentativa(s))\n",
			cGreen, cReset, res.rede.HTTPStatus, res.rede.DurationMs, res.rede.Attempts)
	} else {
		fmt.Printf("  %s!!%s  Webhook nao enviado: %s\n", cYellow, cReset, res.rede.Reason)
		if res.rede.IP != "" {
			fmt.Printf("  %s--%s  Rede: %s %s gw %s dns %s\n", cGray, cReset,
				res.rede.Interface, res.rede.IP,
				valorOuTraco(res.rede.Gateway), valorOuTraco(res.rede.DNS))
		}
	}

	if res.pendEnviados > 0 {
		fmt.Printf("  %sOK%s  %d registro(s) pendente(s) reenviado(s)\n",
			cGreen, cReset, res.pendEnviados)
	}
	if res.pendRestantes > 0 {
		fmt.Printf("  %s!!%s  %d ainda pendente(s) em coletas/pendentes.jsonl\n",
			cYellow, cReset, res.pendRestantes)
	}

	if r.IDDuplicado {
		fmt.Printf("%s%s%s\n", cRed, linha, cReset)
		fmt.Printf("  %s!!  ID %s JA EXISTE no arquivo.%s\n", cRed, r.IDMSCM, cReset)
	}

	if len(inv.Errors) > 0 {
		fmt.Printf("%s%s%s\n", cGray, traco, cReset)
		for _, e := range inv.Errors {
			fmt.Printf("  %s- %s%s\n", cGray, e, cReset)
		}
	}

	fmt.Printf("%s%s%s\n", cGreen, linha, cReset)
}

func memoriaTexto(r Resumo) string {
	if r.MemoriaProvisoria {
		if r.MemoriaMedidaGB > 0 {
			return fmt.Sprintf("TESTE — %d GB nao conta", r.MemoriaMedidaGB)
		}
		return "TESTE — nao conta"
	}
	if r.MemoriaGB <= 0 {
		return "nao detectada"
	}
	return fmt.Sprintf("%d GB", r.MemoriaGB)
}

func linhaBateria(present bool, saude, ciclos int) string {
	if !present {
		return "nao tem"
	}
	if saude <= 0 {
		return "sim — saude nao informada"
	}
	s := fmt.Sprintf("sim — saude %d%%", saude)
	if ciclos > 0 {
		s += fmt.Sprintf(" (%d ciclos)", ciclos)
	}
	return s
}

func linhaDisco(temHD bool, discos, hdGB int, tipo string, totalGB int) string {
	if !temHD {
		return "SEM HD"
	}
	if discos == 1 {
		if tipo == "" {
			tipo = "DISCO"
		}
		if hdGB <= 0 {
			return tipo + " sem tamanho"
		}
		return tipo + " " + rotuloGB(hdGB)
	}
	if totalGB <= 0 {
		return fmt.Sprintf("%d discos", discos)
	}
	return fmt.Sprintf("%d discos, %s", discos, rotuloGB(totalGB))
}

func rotuloGB(gb int) string {
	if gb >= 1000 {
		return fmt.Sprintf("%.1f TB", float64(gb)/1000)
	}
	return fmt.Sprintf("%d GB", gb)
}

func textoBIOSValor(v string) string {
	switch v {
	case "sim":
		return "SIM"
	case "nao":
		return "nao"
	case "nao_sei":
		return "NAO VERIFICADO"
	}
	return "-"
}

func printOk(msg string)   { fmt.Printf("  %sOK%s  %s\n", cGreen, cReset, msg) }
func printInfo(msg string) { fmt.Printf("  %s--%s  %s\n", cGray, cReset, msg) }
func printWarn(msg string) { fmt.Printf("  %s!!%s  %s\n", cYellow, cReset, msg) }
func printErro(msg string) { fmt.Printf("  %sXX%s  %s\n", cRed, cReset, msg) }

func valorOuTraco(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func truncar(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n < 4 {
		return s[:n]
	}
	return s[:n-3] + "..."
}

func formatarBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func inventoryJSON(inv Inventory) string {
	out, err := json.MarshalIndent(inv, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(out)
}

var _ = strconv.Itoa
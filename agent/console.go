package main

import (
	"encoding/json"
	"fmt"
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

const largura = 60

func limparTela() {
	fmt.Print("\033[2J\033[H")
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
}

// printHardware mostra o que foi detectado, antes de qualquer ID.
func printHardware(inv Inventory) {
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

	campo("FABRICANTE", inv.Manufacturer)
	campo("MODELO", inv.Model)
	campo("SERIAL", inv.Serial)
	campo("PROCES.", truncar(inv.CPU, 44))
	campo("BATERIA", textoBateria(inv))
	campo("HD", textoDisco(inv))

	if inv.RAMProvisoria {
		campo("MEMORIA", "PENTE DE TESTE (nao conta)")
		if inv.RAMBytesMedido > 0 {
			campo("", "medido: "+formatarBytes(inv.RAMBytesMedido))
		}
	} else {
		campo("MEMORIA", formatarBytes(inv.RAMBytes))
	}

	if len(inv.Disks) == 0 {
		campo("HD", "NAO DETECTADO")
	} else {
		d := inv.Disks[0]
		m := d.Model
		if m == "" {
			m = "sem modelo"
		}
		campo("HD", fmt.Sprintf("%s %s [%s] %s",
			d.Type, formatarBytes(d.SizeBytes), d.Name, truncar(m, 16)))
		for i, x := range inv.Disks[1:] {
			if i >= 2 {
				campo("", fmt.Sprintf("(+%d outros)", len(inv.Disks)-3))
				break
			}
			campo("", fmt.Sprintf("%s %s [%s]", x.Type, formatarBytes(x.SizeBytes), x.Name))
		}
	}

	if inv.RAMSlotsTotal > 0 {
		campo("SLOTS RAM", fmt.Sprintf("%d total, %d livre(s)",
			inv.RAMSlotsTotal, inv.RAMSlotsFree))
	}

	fmt.Printf("%s%s%s\n", cCyan, linha, cReset)
}

// printResumo e a tela final, com os IDs ja gravados.
func printResumo(inv Inventory, cfg Config, r resultado) {
	linha := strings.Repeat("=", largura)
	traco := strings.Repeat("-", largura)

	fmt.Printf("\n%s%s%s\n", cGreen, linha, cReset)
	fmt.Printf("%s  COLETA CONCLUIDA%s\n", cBold, cReset)
	fmt.Printf("%s%s%s\n", cGreen, linha, cReset)

	campo := func(rotulo, valor string) {
		if valor == "" {
			valor = "-"
		}
		fmt.Printf("  %s%-11s%s %s\n", cWhite, rotulo, cReset, valor)
	}

	campo("LOTE", inv.Lote)
	campo("OPERADOR", inv.Operador)
	campo("ID MSCM", inv.IDMSCM)
	campo("FORNECEDOR", inv.IDFornecedor)
	campo("MODELO", inv.Model)
	campo("SERIAL", inv.Serial)
	campo("BATERIA", textoBateria(inv))
	campo("HD", textoDisco(inv))
	campo("PROCES.", truncar(inv.CPU, 44))
	campo("MEMORIA", memoriaResumo(inv))
	campo("BIOS SENHA", textoBIOS(inv))

	fmt.Printf("%s%s%s\n", cGray, traco, cReset)

	if r.gravaErr != nil {
		fmt.Printf("  %sXX%s  FALHA AO GRAVAR: %s\n", cRed, cReset, r.gravaErr.Error())
	} else {
		fmt.Printf("  %sOK%s  Gravado em coletas/queue.jsonl (%d registros)\n",
			cGreen, cReset, queueCount())
	}

	if r.proximo != "" {
		fmt.Printf("  %sOK%s  Proximo ID MSCM: %s\n", cGreen, cReset, r.proximo)
	} else if r.errProx != nil {
		fmt.Printf("  %s!!%s  Proximo ID NAO atualizado: %s\n", cYellow, cReset, r.errProx.Error())
	}

	if r.enviado {
		fmt.Printf("  %sOK%s  Webhook enviado (HTTP %d, %dms, %d tentativa(s))\n",
			cGreen, cReset, r.rede.HTTPStatus, r.rede.DurationMs, r.rede.Attempts)
	} else {
		fmt.Printf("  %s!!%s  Webhook nao enviado: %s\n", cYellow, cReset, r.rede.Reason)
		if r.rede.IP != "" {
			fmt.Printf("  %s--%s  Rede: %s %s gw %s dns %s\n", cGray, cReset,
				r.rede.Interface, r.rede.IP,
				valorOuTraco(r.rede.Gateway), valorOuTraco(r.rede.DNS))
		}
	}

	if r.duplicado {
		fmt.Printf("%s%s%s\n", cRed, linha, cReset)
		fmt.Printf("  %s!!  ID %s JA EXISTE no arquivo.%s\n", cRed, inv.IDMSCM, cReset)
	}

	if len(inv.Errors) > 0 {
		fmt.Printf("%s%s%s\n", cGray, traco, cReset)
		for _, e := range inv.Errors {
			fmt.Printf("  %s- %s%s\n", cGray, e, cReset)
		}
	}

	fmt.Printf("%s%s%s\n", cGreen, linha, cReset)
}

func memoriaResumo(inv Inventory) string {
	if inv.RAMProvisoria {
		if inv.RAMBytesMedido > 0 {
			return "TESTE — " + formatarBytes(inv.RAMBytesMedido) + " nao conta"
		}
		return "TESTE — nao conta"
	}
	return formatarBytes(inv.RAMBytes)
}

func textoBIOS(inv Inventory) string {
	switch inv.BIOSPassword {
	case "sim":
		return "SIM"
	case "nao":
		return "nao"
	case "nao_sei":
		return "NAO VERIFICADO"
	}
	return "-"
}

func valorOuTraco(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func printOk(msg string)   { fmt.Printf("  %sOK%s  %s\n", cGreen, cReset, msg) }
func printInfo(msg string) { fmt.Printf("  %s--%s  %s\n", cGray, cReset, msg) }
func printWarn(msg string) { fmt.Printf("  %s!!%s  %s\n", cYellow, cReset, msg) }
func printErro(msg string) { fmt.Printf("  %sXX%s  %s\n", cRed, cReset, msg) }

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
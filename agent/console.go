package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

const (
	cReset  = "\033[0m"
	cBold   = "\033[1m"
	cRed    = "\033[1;31m"
	cGreen  = "\033[1;32m"
	cYellow = "\033[1;33m"
	cGray   = "\033[0;90m"
	cWhite  = "\033[1;37m"
	cCyan   = "\033[1;36m"
	cVerde  = "\033[1;32m"
)

const largura = 60

// printCabecalho aparece uma vez, antes do prompt de ID.
func printCabecalho(cfg Config) {
	linha := strings.Repeat("=", largura)
	fmt.Printf("\n%s%s%s\n", cCyan, linha, cReset)
	fmt.Printf("%s  LogiTecno Inventory%s\n", cBold, cReset)
	fmt.Printf("%s%s%s\n", cCyan, linha, cReset)

	if cfg.Lote != "" {
		fmt.Printf("  %sLote:%s %s\n", cGray, cReset, cfg.Lote)
	} else {
		fmt.Printf("  %sLote:%s %s(nenhum no config.env)%s\n", cGray, cReset, cYellow, cReset)
	}
}

// printConfirmacao e a UNICA tela de dados. Tudo que o operador precisa
// confrontar com a planilha do cliente esta aqui.
func printConfirmacao(inv Inventory, cfg Config, r resultado) {
	linha := strings.Repeat("=", largura)
	traco := strings.Repeat("-", largura)

	fmt.Printf("\n%s%s%s\n", cYellow, linha, cReset)
	fmt.Printf("%s  CONFIRME OS DADOS COM A PLANILHA DO CLIENTE%s\n", cBold, cReset)
	fmt.Printf("%s%s%s\n", cYellow, linha, cReset)

	campo := func(rotulo, valor string) {
		if valor == "" {
			valor = "-"
		}
		fmt.Printf("  %s%-10s%s %s\n", cWhite, rotulo, cReset, valor)
	}

	campo("LOTE", inv.Lote)
	campo("ID MSCM", inv.IDMSCM)
	campo("MODELO", inv.Model)
	campo("PROCES.", truncar(inv.CPU, 46))
	campo("MEMORIA", formatarBytes(inv.RAMBytes))
	campo("SERIAL", inv.Serial)

	if len(inv.Disks) == 0 {
		campo("HD", "NAO DETECTADO")
	} else {
		d := inv.Disks[0]
		modelo := d.Model
		if modelo == "" {
			modelo = "sem modelo"
		}
		campo("HD", fmt.Sprintf("%s %s [%s] %s",
			d.Type, formatarBytes(d.SizeBytes), d.Name, truncar(modelo, 18)))

		extras := len(inv.Disks) - 1
		if extras > 0 {
			resto := inv.Disks[1:]
			if extras > 2 {
				resto = resto[:2]
			}
			for _, x := range resto {
				campo("", fmt.Sprintf("%s %s [%s]", x.Type, formatarBytes(x.SizeBytes), x.Name))
			}
			if extras > 2 {
				campo("", fmt.Sprintf("(+%d outros discos)", extras-2))
			}
		}
	}

	fmt.Printf("%s%s%s\n", cYellow, traco, cReset)

	// Status da gravacao
	if r.gravaErr != nil {
		fmt.Printf("  %sXX  FALHA AO GRAVAR: %s%s\n", cRed, r.gravaErr.Error(), cReset)
	} else {
		fmt.Printf("  %sOK  Gravado%s em coletas/queue.jsonl (%d registros)\n",
			cVerde, cReset, queueCount())
	}

	if r.proximo != "" {
		fmt.Printf("  %sOK%s  Proximo ID MSCM: %s%s%s\n", cVerde, cReset, cBold, r.proximo, cReset)
	} else if r.errProx != nil {
		fmt.Printf("  %s!!%s  Proximo ID NAO atualizado: %s\n", cYellow, cReset, r.errProx.Error())
	}

	if r.webhookOK {
		fmt.Printf("  %sOK%s  Enviado ao webhook\n", cVerde, cReset)
	} else if !cfg.ForceOffline && cfg.WebhookURL != "" {
		fmt.Printf("  %s--%s  Webhook nao enviado (dado salvo local)\n", cGray, cReset)
	}

	if r.duplicado {
		fmt.Printf("%s%s%s\n", cRed, linha, cReset)
		fmt.Printf("  %s!!  ATENCAO: o ID %s ja existe no arquivo.%s\n", cRed, inv.IDMSCM, cReset)
		fmt.Printf("  %s    Verifique se e a mesma maquina ou um erro de digitacao.%s\n", cRed, cReset)
	}

	if len(inv.Errors) > 0 {
		fmt.Printf("%s%s%s\n", cGray, traco, cReset)
		for _, e := range inv.Errors {
			fmt.Printf("  %s- %s%s\n", cGray, e, cReset)
		}
	}

	fmt.Printf("%s%s%s\n", cYellow, linha, cReset)
	fmt.Printf("  %sSe estiver diferente do cliente, ANOTE antes de continuar.%s\n",
		cYellow, cReset)
}

func printOk(msg string)   { fmt.Printf("  %sOK%s  %s\n", cVerde, cReset, msg) }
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

// inventoryJSON existe para debug (DEBUG=1) e nao e exibido por padrao.
func inventoryJSON(inv Inventory) string {
	out, err := json.MarshalIndent(inv, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(out)
}

var _ = os.Stdout
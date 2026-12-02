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
	cGray   = "\033[0;90m"
	cWhite  = "\033[1;37m"
	cCyan   = "\033[1;36m"
)

func printBanner(cfg Config) {
	fmt.Printf("\n%s%s", cCyan, cBold)
	fmt.Println("============================================================")
	fmt.Println("  LogiTecno Inventory — Coleta de Hardware")
	fmt.Println("============================================================")
	fmt.Printf("%s", cReset)
	if cfg.Lote != "" {
		fmt.Printf("  Lote:       %s\n", cfg.Lote)
	} else {
		fmt.Printf("  %sLote:       (nao definido no config.env)%s\n", cYellow, cReset)
	}
	if cfg.IDMSCM != "" {
		fmt.Printf("  ID inicial: %s\n", cfg.IDMSCM)
	}
}

func printDadosParaGravar(inv Inventory) {
	fmt.Printf("\n%s  DADOS COLETADOS%s\n", cWhite, cReset)
	fmt.Printf("%s  ------------------------------------------------------------%s\n", cGray, cReset)

	linha := func(label, valor string) {
		marca := cGreen + "[OK]" + cReset
		if valor == "" || valor == "-" {
			marca = cRed + "[--]" + cReset
		}
		if valor == "" {
			valor = "-"
		}
		fmt.Printf("  %s  %-14s %s\n", marca, label, valor)
	}

	linha("Lote", inv.Lote)
	linha("ID MSCM", inv.IDMSCM)
	linha("Fornecedor", inv.IDFornecedor)
	linha("Serial", inv.Serial)
	linha("Fabricante", inv.Manufacturer)
	linha("Modelo", inv.Model)
	linha("Cod. modelo", inv.ModelCode)
	linha("Chassi", inv.ChassisType)
	linha("Firmware", inv.FirmwareType)
	linha("BIOS", inv.BIOSVendor+" "+inv.BIOSVersion)
	linha("CPU", truncar(inv.CPU, 46))
	linha("RAM", formatarBytes(inv.RAMBytes))
	linha("Slots RAM", fmt.Sprintf("%d total, %d ocupado(s), %d livre(s)",
		inv.RAMSlotsTotal, inv.RAMSlotsTotal-inv.RAMSlotsFree, inv.RAMSlotsFree))
	linha("MACs", fmt.Sprintf("%d interface(s)", len(inv.MACs)))
	linha("Discos", fmt.Sprintf("%d", len(inv.Disks)))

	for _, m := range inv.RAMModules {
		if m.SizeBytes == 0 {
			continue
		}
		fmt.Printf("           slot %-12s %-6s %-6s %s\n",
			m.Slot, m.Type, fmt.Sprintf("%dMHz", m.SpeedMHz), formatarBytes(m.SizeBytes))
	}
	for _, d := range inv.Disks {
		fmt.Printf("           disco %-8s %-5s %-9s %-9s %s\n",
			d.Name, d.Type, formatarBytes(d.SizeBytes), d.Transport, truncar(d.Model, 28))
	}
	for _, mac := range inv.MACs {
		fmt.Printf("           mac   %s\n", mac)
	}

	fmt.Printf("\n%s  JSON que sera gravado no pendrive:%s\n", cGray, cReset)
	fmt.Println(inventoryJSON(inv))
}

func printResultadoFinal(inv Inventory, sent bool) {
	fmt.Printf("\n%s  RESULTADO%s\n", cWhite, cReset)
	fmt.Printf("%s  ------------------------------------------------------------%s\n", cGray, cReset)

	status := "GRAVADO NO PENDRIVE"
	if sent {
		status = "GRAVADO + ENVIADO AO WEBHOOK"
	}
	fmt.Printf("  %s%s%s\n", cGreen, status, cReset)
	fmt.Printf("  Lote:    %s\n", ouTraco(inv.Lote))
	fmt.Printf("  ID MSCM: %s\n", ouTraco(inv.IDMSCM))
	fmt.Printf("  Serial:  %s\n", ouTraco(inv.Serial))
	fmt.Printf("  Modelo:  %s\n", ouTraco(inv.Model))
	fmt.Printf("  Arquivo: %s\n", queuePath())
	fmt.Printf("  No lote: %d registro(s)\n", queueCount())
	fmt.Printf("  Hora:    %s\n", inv.CollectedAt.Local().Format("02/01/2006 15:04:05"))

	if len(inv.Errors) > 0 {
		fmt.Printf("\n%s  AVISOS%s\n", cYellow, cReset)
		for _, e := range inv.Errors {
			fmt.Printf("  %s- %s%s\n", cYellow, e, cReset)
		}
	}
}

func printOk(msg string)   { fmt.Printf("  %sOK%s  %s\n", cGreen, cReset, msg) }
func printInfo(msg string) { fmt.Printf("  %s--%s  %s\n", cGray, cReset, msg) }
func printWarn(msg string) { fmt.Printf("  %s!!%s  %s\n", cYellow, cReset, msg) }
func printErro(msg string) { fmt.Printf("  %sXX%s  %s\n", cRed, cReset, msg) }

func ouTraco(s string) string {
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
	out, err := json.MarshalIndent(inv, "  ", "  ")
	if err != nil {
		return "{}"
	}
	return string(out)
}

// printConfirmacao e o ultimo bloco da tela. Fica visivel ate o Enter.
func printConfirmacao(inv Inventory, cfg Config) {
	const larg = 62

	fmt.Printf("\n%s%s", cYellow, cBold)
	fmt.Println(strings.Repeat("=", larg))
	fmt.Println("  CONFIRME OS DADOS COM A PLANILHA DO CLIENTE")
	fmt.Println(strings.Repeat("=", larg))
	fmt.Printf("%s", cReset)

	campo := func(rotulo, valor string) {
		if valor == "" {
			valor = "-"
		}
		fmt.Printf("  %s%-10s%s %s\n", cWhite, rotulo, cReset, valor)
	}

	campo("LOTE", inv.Lote)
	campo("ID MSCM", inv.IDMSCM)
	campo("MODELO", inv.Model)
	campo("PROCES.", truncar(inv.CPU, 44))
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
			d.Type, formatarBytes(d.SizeBytes), d.Name, truncar(modelo, 22)))
		for i, extra := range inv.Disks[1:] {
			if i >= 2 {
				break
			}
			campo("", fmt.Sprintf("%s %s [%s]", extra.Type,
				formatarBytes(extra.SizeBytes), extra.Name))
		}
	}

	fmt.Printf("%s%s%s\n", cYellow, strings.Repeat("-", larg), cReset)
	fmt.Printf("  %sSe estiver diferente do cliente, ANOTE antes de continuar.%s\n", cYellow, cReset)
	fmt.Printf("  %sPressione %sENTER%s%s para desligar.%s\n",
		cGreen, cBold, cReset, cGreen, cReset)
	if cfg.TempoConfirmar > 0 {
		fmt.Printf("  %s(sem confirmacao, desliga em %d min)%s\n",
			cGray, cfg.TempoConfirmar/60, cReset)
	}
	fmt.Printf("%s%s%s\n", cYellow, strings.Repeat("=", larg), cReset)
}
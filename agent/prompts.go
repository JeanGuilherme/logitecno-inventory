package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// perguntarSimNao aceita s/n. Enter devolve o padrao.
func perguntarSimNao(rotulo, ajuda string, padrao bool, timeout time.Duration) bool {
	for i := 0; i < 5; i++ {
		fmt.Printf("\n  %s%s%s\n", cWhite, rotulo, cReset)
		if ajuda != "" {
			fmt.Printf("  %s%s%s\n", cGray, ajuda, cReset)
		}
		dica := "s/N"
		if padrao {
			dica = "S/n"
		}
		fmt.Printf("  %s[%s] >%s ", cCyan, dica, cReset)
		os.Stdout.Sync()

		v, ok := lerLinha(timeout)
		if !ok {
			fmt.Println()
			return padrao
		}
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "":
			return padrao
		case "s", "sim", "y", "yes", "1":
			return true
		case "n", "nao", "não", "no", "0":
			return false
		}
		printErro("responda s ou n")
	}
	return padrao
}

// perguntarTri aceita s / n / i (nao sei). Existe porque "nao sei" e uma
// resposta legitima e valiosa: chutar errado contamina o dado.
func perguntarTri(rotulo, ajuda, sugerido string, timeout time.Duration) string {
	for i := 0; i < 5; i++ {
		fmt.Printf("\n  %s%s%s\n", cWhite, rotulo, cReset)
		if ajuda != "" {
			fmt.Printf("  %s%s%s\n", cGray, ajuda, cReset)
		}
		fmt.Printf("  %s[s] sim   [n] nao   [i] nao sei   Enter = %s%s\n",
			cGray, cReset, rotuloPadrao(sugerido))
		fmt.Printf("  %s>%s ", cCyan, cReset)
		os.Stdout.Sync()

		v, ok := lerLinha(timeout)
		if !ok {
			fmt.Println()
			return sugerido
		}
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "":
			return sugerido
		case "s", "sim":
			return "sim"
		case "n", "nao", "não":
			return "nao"
		case "i", "?", "nao sei", "não sei":
			return "nao_sei"
		}
		printErro("responda s, n ou i")
	}
	return sugerido
}

func rotuloPadrao(s string) string {
	switch s {
	case "sim":
		return "sim"
	case "nao":
		return "nao"
	}
	return "nao_sei"
}
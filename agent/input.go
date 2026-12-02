package main

import (
	"bufio"
	"os"
	"strings"
	"time"
)

var (
	stdinLines chan string
	stdinAtivo bool
)

func iniciarLeitor() {
	if stdinAtivo {
		return
	}
	stdinAtivo = true
	stdinLines = make(chan string, 8)

	go func() {
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 0, 4096), 8192)
		for sc.Scan() {
			stdinLines <- sc.Text()
		}
		close(stdinLines)
	}()
}

// lerLinha bloqueia ate uma linha chegar.
// timeout <= 0 significa ESPERA INFINITA, nunca retorno imediato.
func lerLinha(timeout time.Duration) (string, bool) {
	iniciarLeitor()

	if timeout <= 0 {
		linha, ok := <-stdinLines
		if !ok {
			return "", false
		}
		return strings.TrimSpace(linha), true
	}

	select {
	case linha, ok := <-stdinLines:
		if !ok {
			return "", false
		}
		return strings.TrimSpace(linha), true
	case <-time.After(timeout):
		return "", false
	}
}
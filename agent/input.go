package main

import (
	"bufio"
	"os"
	"strings"
	"time"
)

// Um unico goroutine lendo stdin durante toda a execucao.
// Evita o vazamento que existia no readWithTimeout antigo.
var (
	stdinLines chan string
	stdinAtivo bool
)

func iniciarLeitor() {
	if stdinAtivo {
		return
	}
	stdinAtivo = true
	stdinLines = make(chan string, 4)

	go func() {
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 0, 4096), 8192)
		for sc.Scan() {
			stdinLines <- sc.Text()
		}
		close(stdinLines)
	}()
}

func lerLinha(timeout time.Duration) (string, bool) {
	iniciarLeitor()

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
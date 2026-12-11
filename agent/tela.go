package main

import (
	"os"
	"strconv"
	"syscall"
	"unsafe"
)

type winsize struct {
	Row    uint16
	Col    uint16
	Xpixel uint16
	Ypixel uint16
}

// largura e a largura efetiva do layout, em colunas de caractere.
// Era const 60; agora vem da tela real.
var largura = 60

// colunasConsole pergunta ao kernel quantas colunas o console tem.
// O fbcon responde fb_width / font_width. E a unica medida honesta
// do que o operador realmente consegue ler.
func colunasConsole() int {
	for _, p := range []string{"/dev/tty0", "/dev/console"} {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		var ws winsize
		_, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(),
			uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&ws)))
		f.Close()
		if e == 0 && ws.Col > 0 {
			return int(ws.Col)
		}
	}
	return 0
}

// larguraGlifo devolve quantos pixels cada caractere ocupa.
// fb_width / colunas diz se a fonte esta grande ou pequena.
func larguraGlifo(cols int) int {
	if cols <= 0 {
		return 0
	}
	w, _, _, _, err := infoFB()
	if err != nil || w <= 0 {
		return 0
	}
	return w / cols
}

// ajustarTela encolhe o layout para caber sem quebrar linha.
// Nunca aumenta: 60 e o maximo por design.
func ajustarTela() {
	cols := colunasConsole()
	if cols <= 0 {
		return
	}
	l := cols - 2
	if l > 60 {
		l = 60
	}
	if l < 34 {
		l = 34
	}
	largura = l
}

// avisoTela devolve uma linha quando fonte e tela estao descombinadas.
// Aparece no cabecalho para o operador saber que existe saida manual.
func avisoTela() string {
	cols := colunasConsole()
	if cols <= 0 {
		return ""
	}
	px := larguraGlifo(cols)
	if px <= 0 {
		return ""
	}
	switch {
	case cols < 60:
		return "tela estreita (" + strconv.Itoa(cols) + " col): use 'letra normal' no menu"
	case px <= 9 && cols >= 120:
		return "letra pequena (" + strconv.Itoa(cols) + " col): use 'letra grande' no menu"
	}
	return ""
}

// truncarCampo corta valores longos no limite da largura atual.
func truncarCampo(s string) string {
	n := largura - 15
	if n < 8 {
		n = 8
	}
	return truncar(s, n)
}
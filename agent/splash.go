package main

import (
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"strconv"
	"strings"
	"syscall"
)

const splashErrPath = "/tmp/splash.err"
const splashOKPath = "/tmp/splash.ok"

// Ordem de preferencia. PNG primeiro: sem perda e e o formato que o
// GRUB tambem usa. JPEG serve quando o PNG esta corrompido ou foi
// exportado em formato que o decodificador nao le.
var splashCandidatos = []string{"/logo.png", "/logo.jpg", "/logo.jpeg"}

type splashResultado struct {
	Arquivo string
	Largura int
	Altura  int
	FBW     int
	FBH     int
	BPP     int
}

// rodarSplash tenta cada candidato ate um funcionar e registra o motivo
// exato quando todos falham. Nunca e fatal: a coleta nao depende disso.
func rodarSplash() error {
	// Ja falhou neste boot: nao insiste. O /init ja avisou o operador,
	// e repetir so gasta tempo sem mudar nada.
	if _, err := os.Stat(splashErrPath); err == nil {
		return fmt.Errorf("splash desativado neste boot (falha anterior)")
	}

	var motivos []string
	encontrou := false

	for _, c := range splashCandidatos {
		if _, err := os.Stat(c); err != nil {
			continue
		}
		encontrou = true

		r, err := desenharSplash(c)
		if err != nil {
			motivos = append(motivos, fmt.Sprintf("%s: %v", c, err))
			continue
		}

		_ = os.WriteFile(splashOKPath, []byte(fmt.Sprintf(
			"%s %dx%d em fb %dx%d %dbpp\n",
			r.Arquivo, r.Largura, r.Altura, r.FBW, r.FBH, r.BPP)), 0644)
		return nil
	}

	if !encontrou {
		motivos = append(motivos, "nenhuma imagem no pendrive (logo.png/logo.jpg)")
	}

	msg := strings.Join(motivos, " | ")
	_ = os.WriteFile(splashErrPath, []byte(msg+"\n"), 0644)
	return fmt.Errorf("%s", msg)
}

func desenharSplash(caminho string) (splashResultado, error) {
	var res splashResultado
	res.Arquivo = caminho

	img, err := abrirImagem(caminho)
	if err != nil {
		return res, fmt.Errorf("decodificar: %w", err)
	}

	b := img.Bounds()
	res.Largura = b.Dx()
	res.Altura = b.Dy()
	if res.Largura <= 0 || res.Altura <= 0 {
		return res, fmt.Errorf("imagem com dimensao zero")
	}

	w, h, stride, bpp, err := infoFB()
	if err != nil {
		return res, err
	}
	res.FBW, res.FBH, res.BPP = w, h, bpp

	if bpp != 32 && bpp != 24 && bpp != 16 {
		return res, fmt.Errorf("fb0 com %d bpp: suportado 16, 24 e 32", bpp)
	}

	f, err := os.OpenFile("/dev/fb0", os.O_RDWR, 0)
	if err != nil {
		return res, fmt.Errorf("abrir /dev/fb0: %w", err)
	}
	defer f.Close()

	tam := stride * h
	if tam <= 0 {
		return res, fmt.Errorf("fb0 com geometria invalida: %dx%d stride=%d", w, h, stride)
	}

	buf, err := syscall.Mmap(int(f.Fd()), 0, tam,
		syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		return res, fmt.Errorf("mmap fb0: %w", err)
	}
	defer syscall.Munmap(buf)

	pintarFundo(buf, w, h, stride, bpp)
	desenharImagem(buf, w, h, stride, bpp, img)

	return res, nil
}

func abrirImagem(caminho string) (image.Image, error) {
	f, err := os.Open(caminho)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

func lerTexto(caminho string) string {
	b, err := os.ReadFile(caminho)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// dimensoesDeModes le "/sys/class/graphics/fb0/modes" no formato
// "U:1024x768p-60" ou "1024x768", usado quando virtual_size nao existe.
func dimensoesDeModes(s string) (int, int) {
	linha := strings.TrimSpace(strings.Split(strings.TrimSpace(s), "\n")[0])
	if linha == "" {
		return 0, 0
	}
	if i := strings.Index(linha, ":"); i >= 0 {
		linha = linha[i+1:]
	}
	if i := strings.IndexAny(linha, "pP "); i > 0 {
		linha = linha[:i]
	}
	p := strings.Split(linha, "x")
	if len(p) != 2 {
		return 0, 0
	}
	w, _ := strconv.Atoi(p[0])
	h, _ := strconv.Atoi(p[1])
	return w, h
}

func infoFB() (w, h, stride, bpp int, err error) {
	vs := lerTexto("/sys/class/graphics/fb0/virtual_size")
	if p := strings.Split(vs, ","); len(p) == 2 {
		w, _ = strconv.Atoi(strings.TrimSpace(p[0]))
		h, _ = strconv.Atoi(strings.TrimSpace(p[1]))
	}
	if w <= 0 || h <= 0 {
		w, h = dimensoesDeModes(lerTexto("/sys/class/graphics/fb0/modes"))
	}

	bpp, _ = strconv.Atoi(lerTexto("/sys/class/graphics/fb0/bits_per_pixel"))
	stride, _ = strconv.Atoi(lerTexto("/sys/class/graphics/fb0/stride"))

	if stride == 0 && bpp > 0 && w > 0 {
		stride = w * bpp / 8
	}
	if w <= 0 || h <= 0 || bpp <= 0 || stride <= 0 {
		return 0, 0, 0, 0, fmt.Errorf(
			"fb0 sem metadados utilizaveis (w=%d h=%d bpp=%d stride=%d)",
			w, h, bpp, stride)
	}
	return w, h, stride, bpp, nil
}

func pintarFundo(buf []byte, w, h, stride, bpp int) {
	for y := 0; y < h; y++ {
		linha := buf[y*stride:]
		for x := 0; x < w; x++ {
			definirPixel(linha, x, bpp, 0, 0, 0)
		}
	}
}

func desenharImagem(buf []byte, w, h, stride, bpp int, img image.Image) {
	sb := img.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return
	}

	escala := float64(w) / float64(sw)
	if e := float64(h) / float64(sh); e < escala {
		escala = e
	}
	dw := int(float64(sw) * escala)
	dh := int(float64(sh) * escala)
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	x0 := (w - dw) / 2
	y0 := (h - dh) / 2

	for y := 0; y < dh; y++ {
		sy := sb.Min.Y + y*sh/dh
		linha := buf[(y0+y)*stride:]
		for x := 0; x < dw; x++ {
			sx := sb.Min.X + x*sw/dw
			r, g, b, _ := img.At(sx, sy).RGBA()
			definirPixel(linha, x0+x, bpp, uint8(r>>8), uint8(g>>8), uint8(b>>8))
		}
	}
}

// definirPixel cobre os tres formatos que existem em campo:
//  32 bpp = XRGB8888 (simpledrm, o mais comum)
//  24 bpp = BGR888   (vesafb antigo, BIOS)
//  16 bpp = RGB565   (vesafb legado)
func definirPixel(linha []byte, x, bpp int, r, g, b uint8) {
	switch bpp {
	case 32:
		i := x * 4
		if i+3 >= len(linha) {
			return
		}
		linha[i] = b
		linha[i+1] = g
		linha[i+2] = r
		linha[i+3] = 0
	case 24:
		i := x * 3
		if i+2 >= len(linha) {
			return
		}
		linha[i] = b
		linha[i+1] = g
		linha[i+2] = r
	case 16:
		i := x * 2
		if i+1 >= len(linha) {
			return
		}
		v := uint16(r>>3)<<11 | uint16(g>>2)<<5 | uint16(b>>3)
		linha[i] = byte(v)
		linha[i+1] = byte(v >> 8)
	}
}

// checarLogo valida a imagem no BUILD. E o que impede um pendrive de
// sair com logo que o GRUB nao le ou que o decodificador recusa.
// Retorna 0 para OK e 1 para falha.
func checarLogo(caminho string) int {
	f, err := os.Open(caminho)
	if err != nil {
		fmt.Printf("ERRO  nao abriu %s: %v\n", caminho, err)
		return 1
	}
	img, formato, err := image.Decode(f)
	f.Close()
	if err != nil {
		fmt.Printf("ERRO  %s nao decodifica: %v\n", caminho, err)
		fmt.Printf("      convert %s -strip PNG24:%s\n", caminho, caminho)
		return 1
	}

	b := img.Bounds()
	w, h := b.Dx(), b.Dy()

	var tam int64
	if info, e := os.Stat(caminho); e == nil {
		tam = info.Size()
	}

	fmt.Printf("arquivo:   %s (%d KB)\n", caminho, tam/1024)
	fmt.Printf("formato:   %s\n", formato)
	fmt.Printf("dimensoes: %dx%d\n", w, h)

	falha := false

	if formato != "png" && formato != "jpeg" {
		fmt.Printf("ERRO  formato %s nao serve (use png ou jpeg)\n", formato)
		falha = true
	}
	if w < 320 || h < 240 {
		fmt.Printf("ERRO  pequena demais: %dx%d\n", w, h)
		falha = true
	}
	if w > 4096 || h > 4096 {
		fmt.Printf("AVISO grande demais: %dx%d (o GRUB pode falhar)\n", w, h)
	}
	if w < 1024 || h < 768 {
		fmt.Printf("AVISO menor que 1024x768: vai ser ampliada na tela\n")
	}

	switch img.(type) {
	case *image.NRGBA64, *image.RGBA64, *image.Gray16:
		fmt.Printf("AVISO 16 bits por canal: o modulo png do GRUB nao le isso\n")
		fmt.Printf("      convert %s -depth 8 PNG24:%s\n", caminho, caminho)
	}

	if falha {
		fmt.Printf("resultado: FALHOU\n")
		return 1
	}
	fmt.Printf("resultado: OK\n")
	return 0
}
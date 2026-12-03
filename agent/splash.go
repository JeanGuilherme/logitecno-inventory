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

// rodarSplash desenha uma imagem direto no framebuffer do console.
// Chamado pelo /init assim que /dev/fb0 existe, para cobrir a tela preta
// entre o kernel assumir o video e o agente comecar a imprimir.
func rodarSplash(caminho string) error {
	img, err := abrirImagem(caminho)
	if err != nil {
		return fmt.Errorf("imagem: %w", err)
	}

	w, h, stride, bpp, err := infoFB()
	if err != nil {
		return err
	}
	if bpp != 32 && bpp != 16 {
		return fmt.Errorf("bpp %d nao suportado (16 ou 32)", bpp)
	}

	f, err := os.OpenFile("/dev/fb0", os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("abrir /dev/fb0: %w", err)
	}
	defer f.Close()

	buf, err := syscall.Mmap(int(f.Fd()), 0, stride*h,
		syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		return fmt.Errorf("mmap: %w", err)
	}
	defer syscall.Munmap(buf)

	desenhar(buf, w, h, stride, bpp, img)
	return nil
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

// infoFB le resolucao, stride e bpp do sysfs. Nao usa ioctl: o sysfs
// ja expoe tudo o que o fbdev informaria, e evita struct fragil.
func infoFB() (w, h, stride, bpp int, err error) {
	vs := lerTexto("/sys/class/graphics/fb0/virtual_size")
	p := strings.Split(vs, ",")
	if len(p) != 2 {
		return 0, 0, 0, 0, fmt.Errorf("virtual_size invalido: %q", vs)
	}
	w, _ = strconv.Atoi(strings.TrimSpace(p[0]))
	h, _ = strconv.Atoi(strings.TrimSpace(p[1]))

	bpp, _ = strconv.Atoi(lerTexto("/sys/class/graphics/fb0/bits_per_pixel"))
	stride, _ = strconv.Atoi(lerTexto("/sys/class/graphics/fb0/stride"))

	if stride == 0 && bpp > 0 {
		stride = w * bpp / 8
	}
	if w <= 0 || h <= 0 || bpp <= 0 || stride <= 0 {
		return 0, 0, 0, 0, fmt.Errorf("framebuffer sem metadados utilizaveis")
	}
	return w, h, stride, bpp, nil
}

func desenhar(buf []byte, w, h, stride, bpp int, img image.Image) {
	// Fundo preto: letterbox limpo quando o aspecto da imagem difere da tela.
	for y := 0; y < h; y++ {
		linha := buf[y*stride:]
		for x := 0; x < w; x++ {
			definirPixel(linha, x, bpp, 0, 0, 0)
		}
	}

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

// definirPixel trata os dois formatos que importam: XRGB8888 (32bpp, o
// padrao do simpledrm) e RGB565 (16bpp, vesafb antigo).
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
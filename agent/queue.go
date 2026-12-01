package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// queuePath resolve onde a fila e gravada.
//   1. LOGITECNO_QUEUE_PATH
//   2. diretorio do proprio binario (pendrive montado)
//   3. /tmp (volatil, ultimo recurso)
func queuePath() string {
	if v := os.Getenv("LOGITECNO_QUEUE_PATH"); v != "" {
		return v
	}

	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(filepath.Dir(exe)) // /mnt/agent/collect -> /mnt
		coletas := filepath.Join(dir, "coletas")
		if testWritable(coletas) {
			return filepath.Join(coletas, "queue.jsonl")
		}
	}

	return "/tmp/queue.jsonl"
}

func testWritable(dir string) bool {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return false
	}
	probe := filepath.Join(dir, ".probe")
	if err := os.WriteFile(probe, []byte("ok"), 0644); err != nil {
		return false
	}
	os.Remove(probe)
	return true
}

func queueAppend(inv Inventory) error {
	path := queuePath()

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("mkdir: %w", err)
	}

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer f.Close()

	line, err := json.Marshal(inv)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	line = append(line, '\n')

	if _, err := f.Write(line); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("fsync: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close: %w", err)
	}

	syncDir(filepath.Dir(path))
	return nil
}

// syncDir garante que a entrada do diretorio tambem chegue no pendrive.
// Sem isso, um pendrive removido logo apos a coleta pode perder o arquivo.
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	defer d.Close()
	_ = d.Sync()
}

func queueCount() int {
	b, err := os.ReadFile(queuePath())
	if err != nil {
		return 0
	}
	n := 0
	for _, c := range b {
		if c == '\n' {
			n++
		}
	}
	return n
}

var errSemFila = errors.New("fila vazia")
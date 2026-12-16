package helper

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const bytesPerMB int64 = 1024 * 1024

// SaveReferenceImage validates and saves a JPEG or PNG reference image.
func SaveReferenceImage(
	fileHeader *multipart.FileHeader,
	uploadDir string,
	maxSizeMB int64,
) (string, error) {
	if fileHeader == nil {
		return "", fmt.Errorf("file gambar tidak ditemukan")
	}

	if strings.TrimSpace(uploadDir) == "" {
		return "", fmt.Errorf("direktori upload tidak boleh kosong")
	}

	if maxSizeMB <= 0 {
		return "", fmt.Errorf("batas ukuran upload harus lebih dari 0")
	}

	maxBytes := maxSizeMB * bytesPerMB

	if fileHeader.Size > maxBytes {
		return "", fmt.Errorf("ukuran gambar melebihi batas %d MB", maxSizeMB)
	}

	src, err := fileHeader.Open()
	if err != nil {
		return "", fmt.Errorf("gagal membuka file gambar: %w", err)
	}
	defer src.Close()

	data, err := io.ReadAll(io.LimitReader(src, maxBytes+1))
	if err != nil {
		return "", fmt.Errorf("gagal membaca file gambar: %w", err)
	}

	if len(data) == 0 {
		return "", fmt.Errorf("file gambar kosong")
	}

	if int64(len(data)) > maxBytes {
		return "", fmt.Errorf("ukuran gambar melebihi batas %d MB", maxSizeMB)
	}

	contentType := http.DetectContentType(data)

	var extension string
	switch contentType {
	case "image/jpeg":
		extension = ".jpg"
	case "image/png":
		extension = ".png"
	default:
		return "", fmt.Errorf("format gambar harus JPEG atau PNG")
	}

	randomBytes := make([]byte, 16)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", fmt.Errorf("gagal membuat nama file: %w", err)
	}

	filename := hex.EncodeToString(randomBytes) + extension

	if err := os.MkdirAll(uploadDir, 0750); err != nil {
		return "", fmt.Errorf("gagal membuat direktori upload: %w", err)
	}

	filePath := filepath.Join(uploadDir, filename)

	if err := os.WriteFile(filePath, data, 0600); err != nil {
		return "", fmt.Errorf("gagal menyimpan gambar: %w", err)
	}

	return filepath.ToSlash(filePath), nil
}

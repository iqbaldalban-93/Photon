package server

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"strings"
)

const maxUploadFileBytes = 64 << 30

var errUploadTooLarge = errors.New("uploaded file is too large")

func savePart(part *multipart.Part, dest string) (err error) {
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		_ = f.Close()
		if err != nil {
			_ = os.Remove(dest)
		}
	}()

	n, err := io.Copy(f, io.LimitReader(part, maxUploadFileBytes+1))
	if err != nil {
		return err
	}
	if n > maxUploadFileBytes {
		return errUploadTooLarge
	}
	return nil
}

func chunkStrings(in []string, size int) [][]string {
	if len(in) == 0 {
		return nil
	}
	var out [][]string
	for i := 0; i < len(in); i += size {
		end := min(i+size, len(in))
		out = append(out, in[i:end])
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func urlPathEscape(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch {
		case r < 0x20 || r == '"' || r == '\\':
			continue
		default:
			sb.WriteRune(r)
		}
	}
	return strings.ReplaceAll(sb.String(), " ", "_")
}

func apiErr(err error) error {
	return fmt.Errorf("google photos API: %w", err)
}

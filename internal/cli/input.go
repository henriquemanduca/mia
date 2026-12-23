package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/henriquemanduca/mia/internal/domain"
)

func readBounded(r io.Reader, maxBytes int) (string, error) {
	limit := int64(maxBytes) + 1
	data, err := io.ReadAll(io.LimitReader(r, limit))
	if err != nil {
		return "", fmt.Errorf("read input: %w", err)
	}
	if len(data) > maxBytes {
		return "", domain.NewUsageError(fmt.Sprintf("memory content exceeds %d bytes (1 MiB)", maxBytes))
	}
	return string(data), nil
}

func readFileBounded(path string, maxBytes int) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", domain.NewUsageError(fmt.Sprintf("cannot open file %q: %v", path, err))
	}
	defer f.Close()
	return readBounded(f, maxBytes)
}

// ReadContentForAdd resolves memory content for 'mia add'.
// Auto-reads stdin when neither --content nor --file is set and stdin is not a TTY.
func ReadContentForAdd(contentFlag, fileFlag string, contentChanged, fileChanged bool, in io.Reader, isTTY bool) (string, error) {
	if contentChanged && fileChanged {
		return "", domain.NewUsageError("--content and --file cannot be used together")
	}

	if fileChanged {
		if fileFlag == "-" {
			return readBounded(in, domain.MaxContentBytes)
		}
		return readFileBounded(fileFlag, domain.MaxContentBytes)
	}

	if contentChanged {
		return contentFlag, nil
	}

	if !isTTY && in != nil {
		return readBounded(in, domain.MaxContentBytes)
	}

	return "", domain.NewUsageError(
		"memory content is required",
		"provide --content <text>, --file <path|->, or pipe content via stdin",
	)
}

// ReadContentForUpdate resolves optional memory content for 'mia update'.
// Never auto-reads stdin to prevent accidental clobbering when agent runners attach /dev/null or empty pipes.
func ReadContentForUpdate(contentFlag, fileFlag string, contentChanged, fileChanged, contentStdin bool, in io.Reader) (*string, error) {
	sources := 0
	if contentChanged {
		sources++
	}
	if fileChanged {
		sources++
	}
	if contentStdin {
		sources++
	}
	if sources > 1 {
		return nil, domain.NewUsageError("--content, --file, and --content-stdin are mutually exclusive")
	}
	if sources == 0 {
		return nil, nil
	}

	var val string
	var err error
	switch {
	case contentStdin:
		val, err = readBounded(in, domain.MaxContentBytes)
	case fileChanged && fileFlag == "-":
		val, err = readBounded(in, domain.MaxContentBytes)
	case fileChanged:
		val, err = readFileBounded(fileFlag, domain.MaxContentBytes)
	case contentChanged:
		val = contentFlag
	}
	if err != nil {
		return nil, err
	}
	if err := domain.ValidateContent(val); err != nil {
		return nil, err
	}
	return &val, nil
}

// ReadPassword reads a secret from an explicit flag, stdin, or environment variable.
func ReadPassword(passwordFlag string, passwordStdin bool, envKey string, lookupEnv func(string) (string, bool), in io.Reader) (string, error) {
	if passwordFlag != "" && passwordStdin {
		return "", domain.NewUsageError("--password and --password-stdin cannot be used together")
	}
	if passwordStdin {
		raw, err := io.ReadAll(io.LimitReader(in, 4096))
		if err != nil {
			return "", fmt.Errorf("read password from stdin: %w", err)
		}
		pw := strings.TrimRight(string(raw), "\r\n")
		if pw == "" {
			return "", domain.NewUsageError("password read from stdin is empty")
		}
		return pw, nil
	}
	if passwordFlag != "" {
		return passwordFlag, nil
	}
	if lookupEnv != nil && envKey != "" {
		if v, ok := lookupEnv(envKey); ok && v != "" {
			return v, nil
		}
	}
	return "", nil
}

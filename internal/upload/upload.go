package upload

import (
	"crypto/rand"
	"encoding/hex"
	"image"
	_ "image/jpeg" // Register image format decoders
	_ "image/png"
	"io"
	"mime/multipart"
	"net/http"

	"github.com/mesud128/addis-eats-backend/internal/validator"
)

// AllowedTypes maps verified MIME types to safe file extensions.
// Security Exclusion: SVG format is deliberately excluded because it is XML-based and can harbor scripts that trigger XSS when served.
var AllowedTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

// ValidateAndName validates image payloads and constructs server-controlled hex keys.
func ValidateAndName(file multipart.File) (string, string, *validator.Error) {
	vErr := &validator.Error{Fields: make(map[string]string)}

	// Content Sniffing: Read leading 512 bytes to inspect magic bytes rather than trusting client Content-Type headers.
	buf := make([]byte, 512)
	n, err := file.Read(buf)
	if err != nil && err != io.EOF {
		vErr.Fields["image"] = "unable to read image file header"
		return "", "", vErr
	}
	actualType := http.DetectContentType(buf[:n])

	// MANDATORY REWIND: Seek cursor back to index 0 so subsequent reads do not truncate the first 512 bytes of stored files.
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		vErr.Fields["image"] = "failed to reset file reader"
		return "", "", vErr
	}

	// Strict Whitelist Matching: Enforce allowed image types.
	ext, ok := AllowedTypes[actualType]
	if !ok {
		vErr.Fields["image"] = "must be a JPEG, PNG or WebP"
		return "", "", vErr
	}

	// Decompression Bomb Defense: Decode image metadata (header only) to check pixel dimensions before full decoding.
	cfg, _, err := image.DecodeConfig(file)
	if err != nil {
		vErr.Fields["image"] = "invalid or corrupted image payload"
		return "", "", vErr
	}

	// Rewind cursor back to start after decoding header.
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		vErr.Fields["image"] = "failed to reset file reader"
		return "", "", vErr
	}

	// Enforce 4000x4000 maximum pixel bound to prevent memory exhaustion.
	if cfg.Width > 4000 || cfg.Height > 4000 {
		vErr.Fields["image"] = "image dimensions must not exceed 4000x4000 pixels"
		return "", "", vErr
	}

	// Hostile Filename Neutralization: Discard client-supplied filenames completely.
	// Generate a 16-byte cryptographically secure random hex string combined with the whitelisted extension.
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	key := hex.EncodeToString(b) + ext

	return key, actualType, nil
}
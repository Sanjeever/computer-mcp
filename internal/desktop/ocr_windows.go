package desktop

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
)

// ALTO stores word geometry in source pixels and confidence on a 0..1 scale.
type altoWord struct {
	// Recognized word.
	Text string `xml:"CONTENT,attr"`
	// Left and top in image coordinates.
	X float64 `xml:"HPOS,attr"`
	Y float64 `xml:"VPOS,attr"`
	// Width and height of the word box.
	Width  float64 `xml:"WIDTH,attr"`
	Height float64 `xml:"HEIGHT,attr"`
	// Tesseract word confidence.
	Confidence float64 `xml:"WC,attr"`
}

func readALTO(r io.Reader, limit int) ([]RecognizedText, bool, error) {
	decoder := xml.NewDecoder(r)
	var words []RecognizedText
	seen := false
	for {
		token, err := decoder.Token()
		if err == io.EOF && seen {
			return words, false, nil
		}
		if err != nil {
			return nil, false, fmt.Errorf("Tesseract ALTO: %w", err)
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if !seen {
			if start.Name.Local != "alto" {
				return nil, false, errors.New("expected Tesseract ALTO document")
			}
			seen = true
		}
		if start.Name.Local != "String" {
			continue
		}
		var word altoWord
		if err := decoder.DecodeElement(&word, &start); err != nil {
			return nil, false, err
		}
		if word.Text == "" {
			continue
		}
		if len(words) == limit {
			return words, true, nil
		}
		bounds := Rect{X: word.X, Y: word.Y, Width: word.Width, Height: word.Height}
		if !bounds.Valid() || !finite(word.Confidence) || word.Confidence < 0 || word.Confidence > 1 {
			return nil, false, errors.New("invalid Tesseract word geometry or confidence")
		}
		words = append(words, RecognizedText{Text: word.Text, Bounds: bounds, Confidence: word.Confidence})
	}
}

func (b *winBackend) Recognize(ctx context.Context, capture Capture, limit int) ([]RecognizedText, bool, error) {
	if b.ocrPath == "" {
		return nil, false, Fail("unsupported_operation", "set COMPUTER_MCP_TESSERACT to a local executable")
	}
	lang := os.Getenv("COMPUTER_MCP_OCR_LANG")
	if lang == "" {
		lang = "eng"
	}
	cmd := exec.CommandContext(ctx, b.ocrPath, "stdin", "stdout", "-l", lang, "alto")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Stdin = bytes.NewReader(capture.Data)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, err
	}
	var diagnostic bytes.Buffer
	cmd.Stderr = &diagnostic
	if err = cmd.Start(); err != nil {
		return nil, false, err
	}
	words, truncated, parseErr := readALTO(io.LimitReader(stdout, 8<<20), limit)
	// Drain even after reaching the region budget so the writer can finish.
	_, drainErr := io.Copy(io.Discard, stdout)
	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	if err != nil {
		return nil, false, Fail("native_error", fmt.Sprintf("Tesseract: %v: %.1024s", err, diagnostic.String()))
	}
	if err = errors.Join(parseErr, drainErr); err != nil {
		return nil, false, err
	}
	return words, truncated, nil
}

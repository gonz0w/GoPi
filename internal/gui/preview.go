package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

const (
	previewBytes = 32 << 10
	previewRows  = 400
	previewID    = "artifact-preview"
)

type previewData struct {
	notice string
	parts  []markdownPart
	image  *widget.Image
}

type artifactPreview struct {
	review *turnReview
	card   *artifactCard
	viewer string
	ctx    context.Context
	cancel context.CancelFunc
	data   previewData
	list   widget.List
	close  widget.Clickable
}

func (a *App) openPreview(card *artifactCard) {
	if card == nil || card.receipt.Kind != "file" || a.cards[card.id] != card {
		return
	}
	a.releasePreview()
	ctx, cancel := context.WithCancel(a.ctx)
	p := &artifactPreview{card: card, viewer: a.agent, ctx: ctx, cancel: cancel}
	p.list.Axis = layout.Vertical
	p.data.notice = "Checking file access…"
	a.preview = p
	a.syncPreview()
	a.nextPreview()
}

// Serialize decoding. A burst of clicks retains only the latest request.
func (a *App) nextPreview() {
	p := a.preview
	if p == nil || a.previewLoading || p.ctx.Err() != nil {
		return
	}
	if p.review != nil {
		a.loadReview(p)
		return
	}
	a.previewLoading = true
	rt, receipt := a.rt, p.card.receipt
	a.worker(func(context.Context) {
		data, state := rt.ReadArtifact(p.ctx, p.viewer, receipt)
		result := previewData{notice: previewNotice(state)}
		if p.ctx.Err() == nil && state == "matches recorded digest" {
			result = decodePreview(receipt.Reference, data)
		}
		a.post(func() {
			a.previewLoading = false
			if a.preview != p {
				a.nextPreview()
				return
			}
			if p.ctx.Err() != nil || a.agent != p.viewer || a.cards[p.card.id] != p.card {
				a.closePreview()
				return
			}
			p.data = result
			p.card.state = state
		})
	})
}

func previewNotice(state string) string {
	switch state {
	case "changed":
		return "File changed. The original bytes are unavailable."
	case "missing":
		return "File is missing or has moved."
	case "too large":
		return "File exceeds the read limit. No preview loaded."
	case "other workspace":
		return "Open this file in its original workspace."
	default:
		return "Access denied or file inaccessible. Check agent permissions and path."
	}
}

func (a *App) syncPreview() {
	if a.preview == nil {
		return
	}
	if a.agent != a.preview.viewer || a.cards[a.preview.card.id] != a.preview.card {
		a.closePreview()
		return
	}
	if a.overlay != overlayNone && a.overlay != overlayInspector {
		a.releasePreview()
		return
	}
	if a.docked("inspector") && !a.panels.HideInspector {
		if a.overlay == overlayInspector {
			a.overlay = overlayNone
			a.requestFocus(focusComposer)
		}
	} else if a.overlay != overlayInspector {
		a.showInspectorOverlay()
	}
}

func (a *App) releasePreview() {
	if a.preview == nil {
		return
	}
	a.preview.cancel()
	a.preview = nil
	delete(a.codeCopy, previewID)
	for key := range a.textSelect {
		if strings.HasPrefix(key, previewID+":") {
			delete(a.textSelect, key)
			delete(a.selectionCopy, key)
		}
	}
}

func (a *App) closePreview() {
	a.releasePreview()
	if a.overlay == overlayInspector {
		a.closeOverlay()
	} else if a.overlay == overlayNone {
		a.requestFocus(focusComposer)
	}
}

func decodePreview(name string, data []byte) previewData {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".png":
		return previewImage(data, png.DecodeConfig, png.Decode)
	case ".jpeg", ".jpg":
		return previewImage(data, jpeg.DecodeConfig, jpeg.Decode)
	}
	if len(data) == 0 {
		return previewData{notice: "Empty file."}
	}
	if !utf8.Valid(data) || bytes.IndexFunc(data, func(r rune) bool { return unicode.IsControl(r) && r != '\t' && r != '\r' && r != '\n' }) >= 0 {
		return previewData{notice: "Binary or non-UTF-8 file. No text preview."}
	}
	var result previewData
	truncated := len(data) > previewBytes
	if truncated {
		data = data[:previewBytes]
		for !utf8.Valid(data) {
			data = data[:len(data)-1]
		}
	}
	kind := "text"
	switch ext {
	case ".md", ".markdown":
		result.parts = parseMarkdown(string(data))
		if len(result.parts) > previewRows {
			result.parts = result.parts[:previewRows]
			truncated = true
		}
		for i := range result.parts {
			result.parts[i].marks = markText(result.parts[i])
		}
	case ".json":
		if !truncated && json.Valid(data) && boundedJSONDepth(data) {
			var pretty bytes.Buffer
			if json.Indent(&pretty, data, "", "  ") == nil {
				data = pretty.Bytes()
				kind = "json"
			}
		} else if !truncated {
			result.notice = "Invalid or deeply nested JSON. Showing plain text."
		}
	case ".yaml", ".yml":
		kind = "yaml"
	case ".go", ".py", ".js", ".ts", ".tsx", ".jsx", ".rs", ".zig", ".java", ".c", ".h", ".cpp", ".sh", ".sql", ".css":
		kind = "source"
	default:
		result.notice = "Plain text preview."
	}
	if result.parts == nil {
		lines := strings.SplitN(string(data), "\n", previewRows+1)
		if len(lines) > previewRows {
			lines = lines[:previewRows]
			truncated = true
		}
		for _, line := range lines {
			p := markdownPart{Kind: kind, Text: line}
			if kind == "source" || kind == "yaml" {
				p.marks = markText(markdownPart{Kind: "code", Text: line})
				if kind == "yaml" {
					if i := strings.Index(line, ":"); i > 0 {
						p.marks = append(p.marks, textMark{kind: "accent", end: utf8.RuneCountInString(line[:i])})
					}
				}
			}
			result.parts = append(result.parts, p)
		}
	}
	if truncated {
		result.notice = "Truncated preview. Only the first 32 KiB and up to 400 rows are shown."
	}
	return result
}

// Prevent indentation from multiplying deeply nested input.
func boundedJSONDepth(data []byte) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	depth := 0
	for {
		tok, err := d.Token()
		if err != nil {
			return err == io.EOF
		}
		if delim, ok := tok.(json.Delim); ok {
			if delim == '{' || delim == '[' {
				depth++
			} else {
				depth--
			}
			if depth > 32 {
				return false
			}
		}
	}
}

func previewImage(data []byte, header func(io.Reader) (image.Config, error), decode func(io.Reader) (image.Image, error)) previewData {
	bad := previewData{notice: "Invalid or incomplete image."}
	cfg, err := header(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return bad
	}
	if cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 4_000_000 {
		return previewData{notice: "Image exceeds 4096 pixels per side or 4 megapixels."}
	}
	img, err := decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != cfg.Width || img.Bounds().Dy() != cfg.Height {
		return bad
	}
	return previewData{image: &widget.Image{Src: paint.NewImageOp(img), Fit: widget.Contain, Position: layout.Center}}
}

func (a *App) layoutPreview(gtx layout.Context, p *artifactPreview) layout.Dimensions {
	if p.close.Clicked(gtx) {
		a.closePreview()
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	if p.review != nil {
		return a.layoutReview(gtx, p)
	}
	return layout.UniformInset(12).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, 14, a.pal.Fg, p.card.title, font.Medium, 2)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.button(gtx, &p.close, btnGhost, "Close", a.pal.Sidebar, a.pal.Accent)
					}))
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 11, a.pal.Muted, "File at open · "+shortRunID(p.card.turn), font.Normal, 2)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if p.data.notice == "" {
					return layout.Dimensions{}
				}
				return a.label(gtx, 12, a.pal.Secondary, p.data.notice, font.Normal, 5)
			}),
			layout.Rigid(layout.Spacer{Height: 10}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if p.data.image != nil {
					return p.data.image.Layout(gtx)
				}
				return material.List(a.th, &p.list).Layout(gtx, len(p.data.parts), func(gtx layout.Context, i int) layout.Dimensions {
					part := p.data.parts[i]
					switch part.Kind {
					case "json":
						return a.layoutJSONLine(gtx, part.Text)
					case "text", "source", "yaml":
						if part.Text == "" {
							return layout.Spacer{Height: 16}.Layout(gtx)
						}
						label := material.Body1(a.th, part.Text)
						label.Color, label.TextSize, label.Font.Typeface = a.pal.Fg, 13, "Go Mono"
						return a.markedLabel(gtx, fmt.Sprintf("%s:line:%d", previewID, i), label, part.marks)
					default:
						return a.layoutMarkdownPart(gtx, previewID, i, i, part, a.pal.Fg)
					}
				})
			}))
	})
}

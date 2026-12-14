package kimi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/filesource"
	"asx/internal/provider/linefile"
)

const (
	queueAssets = "message-queue-assets"
	mediaScheme = "kimi-file://"
)

var queuedAttachment = regexp.MustCompile(`<attachment>(\{[^\n]*?\})</attachment>`)

type queued struct {
	Type string `json:"type"`
	Name string `json:"name"`
	Path string `json:"path"`
	Size int64  `json:"size"`
}

type outputPart struct {
	Type     string `json:"type"`
	ImageURL *struct {
		URL string `json:"url"`
	} `json:"imageUrl"`
}

type mediaMeta struct {
	Name      string `json:"name"`
	MediaType string `json:"mediaType"`
}

func withoutAttachments(text string) (string, []string) {
	var tags []string
	for _, m := range queuedAttachment.FindAllStringSubmatch(text, -1) {
		tags = append(tags, m[1])
	}
	if tags == nil {
		return text, nil
	}
	return strings.TrimRight(queuedAttachment.ReplaceAllString(text, ""), " \n"), tags
}

func (c *checkpoint) promptAttachments(p *Provider, tags []string, turn, item int, b *model.Batch) {
	attach := assemble.Attacher{Session: c.Session.Key, TurnSeq: turn, ItemSeq: item, Batch: b}
	for position, tag := range tags {
		v, err := p.queuedAttachment(tag)
		attach.Add(fmt.Sprintf("attachment:%d:%d:%d", turn, item, position), v, err)
	}
}

func (p *Provider) queuedAttachment(raw string) (model.Attachment, error) {
	var q queued
	if err := json.Unmarshal([]byte(raw), &q); err != nil {
		return model.Attachment{}, errors.New("attachment tag is not valid JSON")
	}
	if q.Type != "image" && q.Type != "file" {
		return model.Attachment{}, assemble.Unsupported("unsupported attachment type %q", q.Type)
	}
	_, rel, queuedCopy := strings.Cut(filepath.ToSlash(q.Path), "/kimi-desktop/"+queueAssets+"/")
	if q.Type != "image" || !queuedCopy || !filepath.IsLocal(rel) {
		return assemble.Reference(q.Name, q.Path, "", q.Size)
	}
	a, err := filesource.ReadAttachment(filepath.Join(p.queue, filepath.FromSlash(rel)), model.AttachmentImage, assemble.MediaType(q.Name), "")
	if errors.Is(err, fs.ErrNotExist) {
		return model.Attachment{}, errors.New("queued attachment was retired")
	}
	if err != nil {
		return model.Attachment{}, err
	}
	if q.Name != "" {
		a.Name = new(q.Name)
	}
	return a, nil
}

func (c *checkpoint) resultImages(p *Provider, at linefile.Location, raw json.RawMessage, turn, item int, b *model.Batch) {
	var parts []outputPart
	if json.Unmarshal(raw, &parts) != nil {
		return
	}
	s, ok := p.source(at.Ref)
	if !ok {
		return
	}
	attach := assemble.Attacher{Session: c.Session.Key, TurnSeq: turn, ItemSeq: item, Batch: b}
	for position, part := range parts {
		if part.Type != "image_url" {
			continue
		}
		key := fmt.Sprintf("attachment:%d:%d:%d", turn, item, position)
		if part.ImageURL == nil {
			attach.Add(key, model.Attachment{}, errors.New("image without a URL"))
			continue
		}
		v, err := sessionMedia(filepath.Join(s.dir, "media"), part.ImageURL.URL)
		attach.Add(key, v, err)
	}
}

func sessionMedia(dir, url string) (model.Attachment, error) {
	id, ok := strings.CutPrefix(url, mediaScheme)
	if !ok || id == "" || !filepath.IsLocal(id) || strings.ContainsAny(id, `/\.`) {
		return model.Attachment{}, assemble.Unsupported("image URL is not session media")
	}
	var meta mediaMeta
	if data, err := os.ReadFile(filepath.Join(dir, "meta", id+".json")); err == nil {
		if json.Unmarshal(data, &meta) != nil {
			return model.Attachment{}, fmt.Errorf("media %s has invalid metadata", id)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return model.Attachment{}, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return model.Attachment{}, err
	}
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), id+".") {
			a, err := filesource.ReadAttachment(filepath.Join(dir, e.Name()), model.AttachmentImage, meta.MediaType, "")
			if err != nil {
				return model.Attachment{}, err
			}
			if meta.Name != "" {
				a.Name = new(meta.Name)
			}
			return a, nil
		}
	}
	return model.Attachment{}, fmt.Errorf("media %s is missing", id)
}
